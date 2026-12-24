package main

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"log"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/diablo2org/launcher/internal/app"
	"github.com/diablo2org/launcher/internal/basegame"
	"github.com/diablo2org/launcher/internal/core"
	"github.com/diablo2org/launcher/internal/fetch"
	"github.com/diablo2org/launcher/internal/fsperm"
	"github.com/diablo2org/launcher/internal/launch"
	"github.com/diablo2org/launcher/internal/logs"
	"github.com/diablo2org/launcher/internal/store"
	"github.com/diablo2org/launcher/internal/updates"
	"github.com/diablo2org/launcher/internal/wine"
)

// The built frontend is embedded, so the launcher ships as a single exe.
//
//go:embed all:frontend/dist
var assets embed.FS

//go:embed examples/slashdiablo/profile.json
var exampleProfile []byte

// listingURL is the published server listing: servers/index.json on the
// repository's default branch.
const listingURL = "https://raw.githubusercontent.com/diablo2org/launcher/main/servers/index.json"

// Development settings, read from the environment. None are set in a normal
// install, and release builds ignore all but envData (see app.DevEnv).
const (
	// envListing is a folder of listing entries to use instead of the
	// published listing.
	envListing = "LAUNCHER_LISTING_DIR"
	// envDevCA is a certificate to trust, for cmd/devserve.
	envDevCA = "LAUNCHER_DEV_CA"
	// envUpdates is a server to check for launcher updates instead of
	// GitHub; see updates.UseSource.
	envUpdates = "LAUNCHER_UPDATES_URL"
	// envData replaces the data folder, to keep test runs separate. It only
	// moves the launcher's own files, so release builds honour it too.
	envData = "LAUNCHER_DATA_DIR"
	// envDevTools opens WebView2's DevTools protocol on this port, so tests
	// can drive the page.
	envDevTools = "LAUNCHER_DEVTOOLS_PORT"
)

func init() {
	application.RegisterEvent[app.UpdateProgress]("update:progress")
	application.RegisterEvent[app.LauncherUpdateProgress]("launcher:update")
	application.RegisterEvent[basegame.Progress]("base:progress")
	application.RegisterEvent[wine.Progress]("wine:progress")
}

func main() {
	// The elevated step behind a UAC prompt for an install folder the player
	// can't create (see fsperm): it does only that and exits, before anything
	// else starts.
	if len(os.Args) > 1 && os.Args[1] == fsperm.Flag {
		os.Exit(fsperm.RunElevated(os.Args[2:]))
	}

	// In the AppImage, WebKit finds its bundled helpers through a relative
	// path (build/linux/Taskfile.yml), and its bubblewrap sandbox can't mount
	// a relative path ("bwrap: Can't create file ././/lib/..."), so the
	// window never opens. The webview shows only the launcher's own bundled
	// pages, so it runs without that sandbox there.
	if runtime.GOOS == "linux" && os.Getenv("APPIMAGE") != "" {
		os.Setenv("WEBKIT_DISABLE_SANDBOX_THIS_IS_DANGEROUS", "1")
	}

	dataDir := os.Getenv(envData)
	if dataDir == "" {
		dir, err := store.DefaultDir()
		if err != nil {
			log.Fatal(err)
		}
		dataDir = dir
	}

	st, err := store.Open(dataDir)
	if err != nil {
		log.Fatal(err)
	}

	// Without a log file the launcher still runs; it just can't help with a
	// bug report.
	if closeLog, err := logs.Setup(dataDir, app.Version); err == nil {
		defer closeLog()
	}

	var clientOpts []fetch.Option
	if ca := app.DevEnv(envDevCA); ca != "" {
		trust, err := fetch.TrustCertificate(ca)
		if err != nil {
			log.Fatal(err)
		}
		clientOpts = append(clientOpts, trust)
	}

	var listing core.Listing = core.RemoteListing{
		URL:    listingURL,
		Client: fetch.New([]string{"raw.githubusercontent.com"}, clientOpts...),
		Store:  st,
	}
	if dir := app.DevEnv(envListing); dir != "" {
		listing = core.DirListing(dir)
	}

	root := appDataRoot(dataDir)
	wineHost := newWineHost(dataDir, root)
	launcher := launch.New(launch.SystemRegistry{}, launch.StartProcess)
	// Natively, Play starts only the boxes that aren't running. Under Wine
	// it can't see them, so it starts them all.
	launcher.SetProcesses(launch.SystemProcesses{})
	if wineHost != nil {
		launcher = launch.NewWithPaths(wineHost.Registry(), wineHost.Start, wine.Paths())
	}
	// Close Diablo II ends every Game.exe and Diablo II.exe: natively, and
	// under Wine, where the game's processes carry those names too.
	launcher.SetCloser(launch.SystemProcesses{})
	launcher.SetWatcher(launch.SystemProcesses{})

	manager, err := core.New(st, listing, launcher, clientOpts...)
	if err != nil {
		log.Fatal(err)
	}
	if wineHost != nil {
		manager.SetWine(wineHost)
	}

	manager.SetBaseInstaller(baseInstaller(root))
	manager.SetLauncherVersion(app.Version)
	// Crashes from runs this launcher didn't see end, and crash reports
	// that couldn't be sent: in the background, once the window is up.
	go func() {
		time.Sleep(15 * time.Second)
		manager.ResumeCrashReports(context.Background())
	}()
	// D2R clients' performance logs: those of runs this launcher didn't see
	// end, then each as its run ends. For as long as the launcher is open,
	// and never waited for.
	go func() {
		time.Sleep(30 * time.Second)
		manager.RunPerfLogs(context.Background())
	}()

	var a *application.App
	var window *application.WebviewWindow
	host := app.Host{
		Updates: updatesClient(clientOpts),
		// The installer runs on its own, shown to the player, and replaces
		// this launcher once it has closed.
		UpdatesDir:   filepath.Join(dataDir, "updates"),
		RunInstaller: updates.Apply,
		// Quit from a frontend call returns first, so the call completes.
		Quit:       func() { go func() { time.Sleep(300 * time.Millisecond); a.Quit() }() },
		OpenFolder: func(path string) error { return a.Env.OpenFileManager(path, false) },
		OpenURL:    func(url string) error { return a.Browser.OpenURL(url) },
		ShowFile:   func(path string) error { return a.Env.OpenFileManager(path, true) },
		SaveFile: func(title, name string) (string, error) {
			return dialogResult(a.Dialog.SaveFile().
				SetMessage(title).
				SetFilename(name).
				AddFilter("Zip files", "*.zip").
				PromptForSingleSelection())
		},
		Emit: func(name string, data any) { a.Event.Emit(name, data) },
		Focus: func() {
			if window != nil {
				window.UnMinimise()
				window.Show()
				window.Focus()
			}
		},
		PickFolder: func(title string) (string, error) {
			return dialogResult(a.Dialog.OpenFile().
				SetTitle(title).
				CanChooseDirectories(true).
				CanChooseFiles(false).
				PromptForSingleSelection())
		},
	}

	servers := app.NewServerService(manager, host)

	a = application.New(application.Options{
		Name:        "Launcher",
		Description: "Launcher for Diablo II private servers",
		Services: []application.Service{
			application.NewService(servers),
			application.NewService(app.NewProfileService(exampleProfile)),
			application.NewService(app.NewSupportService(st, manager, host)),
		},
		// Wails' own problems go to the log file too; its routine messages,
		// such as every asset served, don't.
		Logger:  slog.New(logs.AtLeast(slog.Default().Handler(), slog.LevelWarn)),
		Windows: windowsOptions(),
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
		// A second launch, such as a clicked diablo2org:// link while the
		// launcher is open, hands its arguments to this one and exits.
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: instanceID(),
			OnSecondInstanceLaunch: func(data application.SecondInstanceData) {
				if link := app.LinkArg(data.Args); link != "" {
					app.HandleLink(servers, link, true)
				} else {
					host.Focus()
				}
			},
		},
	})

	// Where the desktop would draw its own title bar anyway, the window keeps
	// it and the top bar leaves out its minimise, maximise and close.
	sysFrame := runtime.GOOS == "linux" && kwinDecorates(os.Getenv)
	startURL := "/"
	if sysFrame {
		startURL = "/?frame=system"
	}

	window = a.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: "D2 Launcher",
		// The old launcher's 1024x600, plus the server rail.
		Width:     1100,
		Height:    640,
		MinWidth:  1000,
		MinHeight: 600,
		// The top bar draws its own controls and drags the window.
		Frameless:        !sysFrame,
		BackgroundColour: application.NewRGB(10, 10, 13),
		// The top bar is a native title bar (CSS app-region), so Windows
		// gives it double-click to maximise, the window menu and snapping.
		Windows: application.WindowsWindow{NonClientRegionSupport: true},
		URL:     startURL,
	})

	// A link the launcher was started with waits for the frontend to load.
	// macOS hands links over as an event instead; on Windows that event
	// repeats the argument, so it's only used on macOS.
	app.HandleLink(servers, app.LinkArg(os.Args[1:]), false)
	if runtime.GOOS == "darwin" {
		a.Event.OnApplicationEvent(events.Common.ApplicationLaunchedWithUrl, func(e *application.ApplicationEvent) {
			app.HandleLink(servers, e.Context().URL(), true)
		})
	}

	if err := a.Run(); err != nil {
		log.Fatal(err)
	}
}

// kwinDecorates reports whether KDE's KWin will draw its title bar on a
// frameless window: on a Plasma Wayland session where GTK talks Wayland.
// GTK 4.14 and older (what the AppImage bundles, built on Ubuntu 24.04)
// announce server-side decorations to KWin for an undecorated window
// (gtk/gtkwindow.c, gtk_window_realize: announce_ssd unless client
// decorated), so KWin adds its frame and the window had two sets of
// buttons. GTK 4.16 fixed that; before it, GTK has no public call to undo
// the announcement. Under X11, KWin honours GTK's no-decorations hint, and GNOME
// never draws server-side frames, so they keep the frameless window.
func kwinDecorates(getenv func(string) string) bool {
	if getenv("WAYLAND_DISPLAY") == "" && getenv("XDG_SESSION_TYPE") != "wayland" {
		return false
	}
	// GDK_BACKEND is a list of backends to try in order; GTK talks Wayland
	// unless another backend comes first.
	if b := strings.TrimSpace(strings.Split(getenv("GDK_BACKEND"), ",")[0]); b != "" && b != "wayland" && b != "*" {
		return false
	}
	for _, d := range strings.Split(getenv("XDG_CURRENT_DESKTOP"), ":") {
		if strings.EqualFold(strings.TrimSpace(d), "KDE") {
			return true
		}
	}
	return false
}

// instanceID names the running launcher for single-instance. A test run with
// its own data folder gets its own, so it can run beside the player's.
func instanceID() string {
	const id = "org.diablo2.launcher"

	dir := os.Getenv(envData)
	if dir == "" {
		return id
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	// Windows and macOS paths are case-insensitive; elsewhere /tmp/Game and
	// /tmp/game are different folders.
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		dir = strings.ToLower(dir)
	}
	sum := sha256.Sum256([]byte(dir))

	return id + "." + hex.EncodeToString(sum[:4])
}

// updatesClient fetches launcher releases from GitHub, or from the server in
// LAUNCHER_UPDATES_URL.
func updatesClient(opts []fetch.Option) *fetch.Client {
	base := app.DevEnv(envUpdates)
	if base == "" {
		return fetch.New(updates.Hosts)
	}

	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" {
		log.Fatalf("%s: %q is not a URL", envUpdates, base)
	}
	updates.UseSource(base)

	return fetch.New([]string{u.Hostname()}, opts...)
}

func windowsOptions() application.WindowsOptions {
	var o application.WindowsOptions
	if v := app.DevEnv(envDevTools); v != "" {
		if port, err := strconv.Atoi(v); err == nil && port >= 1 && port <= 65535 {
			o.AdditionalBrowserArgs = []string{"--remote-debugging-port=" + strconv.Itoa(port)}
		} else {
			slog.Warn("ignoring "+envDevTools+": not a port number", "value", v)
		}
	}

	return o
}

// appDataRoot is where the base game, Wine and their downloads go: the app
// data folder, or a test run's data folder. "" if there's none.
func appDataRoot(dataDir string) string {
	if os.Getenv(envData) != "" {
		return dataDir
	}
	dir, err := store.AppDataDir()
	if err != nil {
		slog.Warn("no app data folder", "err", err)
		return ""
	}
	return dir
}

// baseInstaller installs the base game into the app data folder with the
// legacy-dl that ships beside the launcher.
func baseInstaller(root string) core.BaseInstaller {
	if root == "" {
		return core.BaseInstaller{Unavailable: "there's no folder to install Diablo II into"}
	}

	b := core.BaseInstaller{
		Installer:  basegame.Installer{CacheDir: filepath.Join(root, "cache", "legacy-dl")},
		DefaultDir: filepath.Join(root, "Diablo II"),
	}
	exe, err := basegame.Find()
	if err != nil {
		slog.Warn("base game installs unavailable", "err", err)
		b.Unavailable = err.Error()
	}
	b.Exe = exe

	return b
}

// dialogResult turns a dialog the player closed into "", which callers take
// as cancelled. On Windows Wails reports that as an error, "cancelled by
// user" (its internal go-common-file-dialog ErrorCancelled), which the
// launcher showed as a failure.
func dialogResult(path string, err error) (string, error) {
	if err != nil && err.Error() == "cancelled by user" {
		return "", nil
	}
	return path, err
}
