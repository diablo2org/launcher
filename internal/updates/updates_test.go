package updates

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/diablo2org/launcher/internal/fetch"
)

func TestNewer(t *testing.T) {
	for _, tt := range []struct {
		a, b string
		want bool
	}{
		{"v1.2.0", "v1.1.9", true},
		{"v1.10.0", "v1.9.0", true},
		{"v2.0.0", "v1.99.99", true},
		{"v1.2.0", "v1.2.0", false},
		{"v1.1.0", "v1.2.0", false},
		{"v1.2.0-rc1", "v1.1.0", false},
		{"v1.2.0", "dev", false},
		{"latest", "v1.0.0", false},
	} {
		if got := Newer(tt.a, tt.b); got != tt.want {
			t.Errorf("Newer(%q, %q) = %v", tt.a, tt.b, got)
		}
	}
}

func TestCheck(t *testing.T) {
	body := `{"tag_name":"v0.2.0","html_url":"https://github.com/diablo2org/launcher/releases/tag/v0.2.0","draft":false,"prerelease":false}`
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(body))
	}))
	defer srv.Close()

	u, _ := url.Parse(srv.URL)
	c := fetch.New([]string{u.Hostname()}, fetch.WithHTTPClient(srv.Client()))
	ctx := context.Background()

	r, err := Check(ctx, c, srv.URL, "v0.1.0")
	if err != nil || r == nil || r.Version != "v0.2.0" {
		t.Errorf("Check = %+v, %v", r, err)
	}

	if r, _ := Check(ctx, c, srv.URL, "v0.2.0"); r != nil {
		t.Errorf("same version reported as an update: %+v", r)
	}

	if r, _ := Check(ctx, c, srv.URL, "dev"); r != nil {
		t.Errorf("dev build reported an update: %+v", r)
	}

	body = `{"tag_name":"v9.9.9","html_url":"https://evil.example/installer.exe"}`
	if r, _ := Check(ctx, c, srv.URL, "v0.1.0"); r != nil {
		t.Errorf("non-GitHub release page accepted: %+v", r)
	}
}

// releaseServer serves a release whose installer is body, with the given
// digest, and a checksums file.
func releaseServer(t *testing.T, body, digest, sums string) (*fetch.Client, string) {
	t.Helper()

	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		base := srv.URL + "/releases/download/v0.2.0/"
		name := "launcher-" + runtime.GOARCH + "-installer.exe"
		switch r.URL.Path {
		case "/latest":
			fmt.Fprintf(w, `{"tag_name":"v0.2.0","html_url":"https://github.com/diablo2org/launcher/releases/tag/v0.2.0","assets":[
				{"name":%q,"size":%d,"browser_download_url":%q,"digest":%q},
				{"name":"SHA256SUMS.txt","size":%d,"browser_download_url":%q}]}`,
				name, len(body), base+name, digest, len(sums), base+"SHA256SUMS.txt")
		case "/releases/download/v0.2.0/" + name:
			w.Write([]byte(body))
		case "/releases/download/v0.2.0/SHA256SUMS.txt":
			w.Write([]byte(sums))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	oldLatest, oldPrefix := LatestURL, downloadPrefix
	UseSource(srv.URL)
	t.Cleanup(func() { LatestURL, downloadPrefix = oldLatest, oldPrefix })

	u, _ := url.Parse(srv.URL)
	return fetch.New([]string{u.Hostname()}, fetch.WithHTTPClient(srv.Client())), LatestURL
}

func sha(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// onWindows has the update check behave as on Windows, where the launcher
// updates itself in place.
func onWindows(t *testing.T) {
	old := hostOS
	hostOS = "windows"
	t.Cleanup(func() { hostOS = old })
}

func TestCheckFindsInstaller(t *testing.T) {
	onWindows(t)
	ctx := context.Background()
	body := "new installer"
	name := "launcher-" + runtime.GOARCH + "-installer.exe"

	// GitHub's digest.
	c, latest := releaseServer(t, body, "sha256:"+sha(body), "")
	r, err := Check(ctx, c, latest, "v0.1.0")
	if err != nil || r == nil || r.Installer == nil {
		t.Fatalf("Check = %+v, %v", r, err)
	}
	if r.Installer.Name != name || r.Installer.SHA256 != sha(body) || r.Installer.Size != int64(len(body)) {
		t.Errorf("installer = %+v", r.Installer)
	}

	// No digest: the checksums file.
	c, latest = releaseServer(t, body, "", sha("other")+"  launcher-other.exe\n"+sha(body)+" *"+name+"\n")
	r, _ = Check(ctx, c, latest, "v0.1.0")
	if r == nil || r.Installer == nil || r.Installer.SHA256 != sha(body) {
		t.Errorf("from checksums: %+v", r)
	}

	// No hash anywhere: still an update, but only the release page.
	c, latest = releaseServer(t, body, "", "")
	r, _ = Check(ctx, c, latest, "v0.1.0")
	if r == nil || r.Installer != nil {
		t.Errorf("without a hash: %+v", r)
	}
}

func TestCheckIgnoresInstallersElsewhere(t *testing.T) {
	onWindows(t)
	c, latest := releaseServer(t, "x", "sha256:"+sha("x"), "")
	downloadPrefix = "https://github.com/diablo2org/launcher/releases/download/"

	r, _ := Check(context.Background(), c, latest, "v0.1.0")
	if r == nil || r.Installer != nil {
		t.Errorf("installer from another place accepted: %+v", r)
	}
}

func TestDownload(t *testing.T) {
	onWindows(t)
	ctx := context.Background()
	body := "new installer"
	c, latest := releaseServer(t, body, "sha256:"+sha(body), "")
	r, _ := Check(ctx, c, latest, "v0.1.0")
	dir := t.TempDir()

	path, err := Download(ctx, c, r.Installer, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != body || filepath.Dir(path) != dir {
		t.Errorf("downloaded %q to %s", data, path)
	}

	// Again, over the earlier download.
	if _, err := Download(ctx, c, r.Installer, dir, nil); err != nil {
		t.Errorf("second download: %v", err)
	}

	// A file that doesn't match its hash is refused.
	bad := *r.Installer
	bad.SHA256 = sha("something else")
	if _, err := Download(ctx, c, &bad, t.TempDir(), nil); err == nil {
		t.Error("mismatched installer accepted")
	}

	bad = *r.Installer
	bad.Name = `..\launcher-installer.exe`
	if _, err := Download(ctx, c, &bad, t.TempDir(), nil); err == nil {
		t.Error("installer name with a path accepted")
	}
}

func TestPackageURL(t *testing.T) {
	old := downloadPrefix
	defer func() { downloadPrefix = old }()
	downloadPrefix = "https://github.com/diablo2org/launcher/releases/download/"
	base := downloadPrefix + "v1.2.0/"
	assets := []asset{
		{Name: "launcher-v1.1.0-x86_64.AppImage", DownloadURL: base + "launcher-v1.1.0-x86_64.AppImage"},
		{Name: "launcher-amd64-installer.exe", DownloadURL: base + "launcher-amd64-installer.exe"},
		{Name: "launcher-v1.2.0-universal.dmg", DownloadURL: base + "launcher-v1.2.0-universal.dmg"},
		{Name: "launcher-v1.2.0-x86_64.AppImage", DownloadURL: base + "launcher-v1.2.0-x86_64.AppImage"},
		{Name: "launcher-v1.2.0-arm64.dmg", DownloadURL: "https://example.com/launcher-v1.2.0-arm64.dmg"},
		// An older package left in the release comes first; it's never offered.
		{Name: "launcher-v1.1.0-universal.dmg", DownloadURL: base + "launcher-v1.1.0-universal.dmg"},
	}

	tests := []struct{ goos, goarch, want string }{
		{"darwin", "arm64", base + "launcher-v1.2.0-universal.dmg"},
		{"darwin", "amd64", base + "launcher-v1.2.0-universal.dmg"},
		{"linux", "amd64", base + "launcher-v1.2.0-x86_64.AppImage"},
		{"linux", "arm64", ""},
		{"windows", "amd64", ""},
	}
	for _, tt := range tests {
		if got := packageURL("v1.2.0", assets, tt.goos, tt.goarch); got != tt.want {
			t.Errorf("%s/%s: %q, want %q", tt.goos, tt.goarch, got, tt.want)
		}
	}

	// A package published anywhere else isn't offered.
	elsewhere := []asset{{Name: "launcher-v1.2.0-universal.dmg", DownloadURL: "https://example.com/launcher-v1.2.0-universal.dmg"}}
	if got := packageURL("v1.2.0", elsewhere, "darwin", "arm64"); got != "" {
		t.Errorf("offered a package from elsewhere: %q", got)
	}
}

func TestCheckOffersPackageOffWindows(t *testing.T) {
	old, oldSelf := hostOS, selfUpdate
	hostOS, selfUpdate = "linux", func() bool { return false }
	defer func() { hostOS, selfUpdate = old, oldSelf }()

	// A release with a valid Windows installer: off Windows it isn't used.
	c, latest := releaseServer(t, "new installer", "sha256:"+sha("new installer"), "")
	r, err := Check(context.Background(), c, latest, "v0.1.0")
	if err != nil || r == nil {
		t.Fatalf("Check = %+v, %v", r, err)
	}
	if r.Installer != nil {
		t.Errorf("a Windows installer was offered on Linux: %+v", r.Installer)
	}
}

// Where the launcher can replace itself, this system's package is what it
// updates from, with its hash; a Windows installer still never is.
func TestCheckSelfUpdatePackage(t *testing.T) {
	old, oldSelf := hostOS, selfUpdate
	hostOS, selfUpdate = "darwin", func() bool { return true }
	defer func() { hostOS, selfUpdate = old, oldSelf }()

	body := "dmg bytes"
	name := "launcher-v0.2.0-universal.dmg"
	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		base := srv.URL + "/releases/download/v0.2.0/"
		if r.URL.Path != "/latest" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `{"tag_name":"v0.2.0","html_url":"https://github.com/diablo2org/launcher/releases/tag/v0.2.0","assets":[
			{"name":"launcher-amd64-installer.exe","size":3,"browser_download_url":%q,"digest":%q},
			{"name":%q,"size":%d,"browser_download_url":%q,"digest":%q}]}`,
			base+"launcher-amd64-installer.exe", "sha256:"+sha("exe"), name, len(body), base+name, "sha256:"+sha(body))
	}))
	t.Cleanup(srv.Close)
	oldLatest, oldPrefix := LatestURL, downloadPrefix
	UseSource(srv.URL)
	t.Cleanup(func() { LatestURL, downloadPrefix = oldLatest, oldPrefix })
	u, _ := url.Parse(srv.URL)
	c := fetch.New([]string{u.Hostname()}, fetch.WithHTTPClient(srv.Client()))

	r, err := Check(context.Background(), c, LatestURL, "v0.1.0")
	if err != nil || r == nil || r.Installer == nil {
		t.Fatalf("Check = %+v, %v", r, err)
	}
	if r.Installer.Name != name || r.Installer.SHA256 != sha(body) {
		t.Errorf("installer = %+v, want the dmg", r.Installer)
	}

	selfUpdate = func() bool { return false }
	if r, _ := Check(context.Background(), c, LatestURL, "v0.1.0"); r == nil || r.Installer != nil {
		t.Errorf("a launcher that can't replace itself got %+v", r)
	}
}
