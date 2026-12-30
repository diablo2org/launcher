<p align="center">
  <img src="build/appicon.png" alt="D2 Launcher" width="128">
</p>

<h1 align="center">D2 Launcher</h1>

<p align="center">
  <b>One open-source launcher for Diablo II: Lord of Destruction private servers.</b><br>
  Install the game, keep each server up to date, and play, all from one window.
</p>

<p align="center">
  <a href="https://github.com/diablo2org/launcher/releases/latest"><img alt="Latest release" src="https://img.shields.io/github/v/release/diablo2org/launcher?style=for-the-badge&color=8f3131"></a>
  <a href="https://github.com/diablo2org/launcher/releases"><img alt="Downloads" src="https://img.shields.io/github/downloads/diablo2org/launcher/total?style=for-the-badge&color=e0731f"></a>
  <a href="https://github.com/diablo2org/launcher/actions/workflows/ci.yml"><img alt="CI" src="https://img.shields.io/github/actions/workflow/status/diablo2org/launcher/ci.yml?branch=main&style=for-the-badge&label=CI"></a>
  <a href="LICENSE"><img alt="License: MIT" src="https://img.shields.io/badge/license-MIT-2ea44f?style=for-the-badge"></a>
  <br>
  <img alt="Windows, macOS, Linux" src="https://img.shields.io/badge/Windows%20%C2%B7%20macOS%20%C2%B7%20Linux-6e7681?style=for-the-badge">
</p>

<p align="center">
  <a href="https://github.com/diablo2org/launcher/releases/latest"><img alt="Download D2 Launcher" src="https://img.shields.io/badge/%E2%AC%87%20Download-D2%20Launcher-8f3131?style=for-the-badge&labelColor=5c0202" height="44"></a>
</p>

<p align="center">
  <a href="#what-it-does">What it does</a> ·
  <a href="#quick-start">Quick start</a> ·
  <a href="#faq">FAQ</a> ·
  <a href="#reporting-bugs">Reporting bugs</a> ·
  <a href="#for-server-teams">For server teams</a> ·
  <a href="#development">Development</a>
</p>

---

<p align="center">
  <img src="docs/img/server.png" alt="SlashDiablo's page in the launcher: its art, links and news, with Play; Hellforged pinned below it in the bar on the left" width="100%">
</p>

<table>
  <tr>
    <td width="50%"><img src="docs/img/get-diablo.png" alt="The Get Diablo II step: install Diablo II from Blizzard, or use a copy already installed"></td>
    <td width="50%"><img src="docs/img/settings.png" alt="SlashDiablo's game settings: maphack, HD mod and D2GL versions, boxes to launch and D2GL profiles"></td>
  </tr>
  <tr>
    <td align="center"><sub>First run: install Diablo II from Blizzard, or point it at your copy</sub></td>
    <td align="center"><sub>Each server's own options: components, multibox and more</sub></td>
  </tr>
</table>

## What it does

- **Gets you Diablo II.** It downloads Diablo II and Lord of Destruction from
  Blizzard's own servers (about 2 GB) and installs them with the CD keys from
  your own copies. Already have the game? Point it at your folder instead.
- **Keeps servers apart.** Every server gets its own folder inside your
  Diablo II install. Your game files are never changed, and servers on
  different patches don't get in each other's way.
- **Keeps everything up to date.** When a server patches, one click downloads
  only the files that changed, each checked before it's used. Verify files
  repairs anything that got damaged. On Windows the launcher updates itself
  too.
- **Pin up to three servers.** They sit in the bar on the left: switch with a
  click or **Ctrl+1, 2 and 3**. Every listed server is under All servers, and
  you can add one that isn't listed by its URL.
- **Extras, where a server offers them.** A maphack, the D2GL renderer, an HD
  mod and other components, each with versions to pick from, plus the
  server's own settings (windowed, no sound, maphack options and so on).
  Before a server's first install you see each optional part with its
  download size, and leave out what you don't want.
- **Multibox.** Start several copies at once, with a delay between them; with
  D2GL each box can keep its own resolution.
- **News and ladder** from each server, right on its page.
- **Coming from the old SlashDiablo launcher?** Your settings are brought
  across on first run.

**Windows** gets a per-user installer (no admin needed) that updates itself.
**macOS** (a signed and notarized universal DMG) and **Linux** (AppImage,
.deb or .rpm) run the game under Wine, which the launcher sets up for you; on
those, an update opens the new download.

## Quick start

1. **Download** the launcher for your system from the
   [latest release](https://github.com/diablo2org/launcher/releases/latest)
   (on Windows, `launcher-amd64-installer.exe`) and install it.
2. **Pick your servers.** Choose up to three to pin; you can change them any
   time.
3. **Get Diablo II.** Let the launcher install it with your CD keys, or choose
   the folder where it's already installed. Press **Install** on your
   server's page if it isn't set up yet (a fresh game install sets up your
   first server too), then **Play**. If a server has optional parts, such as
   HD art, you tick the ones you want before anything downloads; change them
   later under Settings, Game.

## FAQ

<details>
<summary><b>Is it safe? Does it touch my Diablo II install?</b></summary>

Your install's own files are never modified. The only thing the launcher adds
to it is one folder per server (`Diablo II\<server>\`), holding that server's
files. Pressing Play sets the Battle.net values Diablo II reads from the
registry (the server's gateway, and its save folder where it keeps its own),
just as other launchers do. The launcher is open source, and releases are
code signed on Windows and notarized on macOS.

Server files come only over HTTPS from the hosts that server lists, every
file's hash is checked, and no file is written in place, so an interrupted
update can't leave a half-written game.
</details>

<details>
<summary><b>Do I need CD keys?</b></summary>

Only to let the launcher install Diablo II for you: enter the keys from your
own copies of Diablo II and Lord of Destruction (your Blizzard account lists
them under Games &amp; Subscriptions). They're stored only inside the game's
own files on your computer, as Blizzard's installer does, and the launcher
never logs them. If you already have the game installed, you don't type them
again.
</details>

<details>
<summary><b>Which Diablo II version do I need?</b></summary>

Any. Each server ships its own game files for its patch, and one base install
serves them all. A fresh install from the launcher is 1.14d unless you pick
another under Advanced.
</details>

<details>
<summary><b>My server isn't in the list.</b></summary>

Ask its team to get listed (see [For server teams](#for-server-teams)). Until
then, if they publish a profile, add it from All servers by its URL, or with a
`diablo2org://add` link from their website.
</details>

<details>
<summary><b>Where are the logs? How do I report a bug?</b></summary>

**Settings → General → Bug report.** *Create* shows you exactly what goes in
(the launcher's logs, Diablo II's crash logs and your settings, with your
user folder replaced by `%USERPROFILE%`) and saves it as a zip to attach to
your report. Nothing is uploaded unless a server sets up its own report
address, and then only after you press Send. There are two exceptions, each
with its own switch.

**Crash reports** go to servers with their own Discord login (such as
Hellforged): when Diablo II crashes there, its crash log goes to that
server's team, with your user folder and login left out. Turn this off
under **Settings → General → Send crash reports to the server**.

**Performance logs** go to such a server after you play it with its
Diablo II: Resurrected client, so its team can see how the client runs: your
PC's parts and Windows version, graphics settings, frame times and the areas
you were in, with no names or chat. They're sent once you've stopped playing. Turn this off under
**Settings → General → Send performance logs to the server**.

*Logs* opens the folder:

- Windows: `%LOCALAPPDATA%\diablo2org\launcher\logs\launcher.log`
- macOS: `~/Library/Caches/diablo2org/launcher/logs/launcher.log`
- Linux: `~/.cache/diablo2org/launcher/logs/launcher.log`

On macOS and Linux, Wine's output goes to `wine.log` in the same folder. If
the game hangs under Wine and `wine.log` is empty, turn on **Settings →
General → Wine trace (for troubleshooting)**, start the game again, then
make a bug report: `wine.log` then shows the DLLs it loaded and where it
stopped. Turn it off afterwards, as it slows the game.
</details>

<details>
<summary><b>Can I play a Resurrected server on a Mac?</b></summary>

Yes. Diablo II: Resurrected clients run in the CrossOver, Whisky or Wine
bottle Battle.net uses for D2R. Install D2R from Battle.net in that bottle
and start it once, then in **Settings → General** choose the D2R folder and
the bottle if the launcher hasn't found them. The launcher's own Wine is for
classic Diablo II; Resurrected needs CrossOver, or Whisky with Game Porting
Toolkit's D3DMetal.
</details>

<details>
<summary><b>The game crashes as it starts on Windows.</b></summary>

Try **Settings → Game → Turn off DEP**, which turns off Data Execution
Prevention for that game only.
</details>

## Reporting bugs

Found a bug in the launcher? [Open an issue](https://github.com/diablo2org/launcher/issues/new)
with what you did, what happened, and the bug report zip from
Settings → General → Bug report. Problems with a server itself (lag,
characters, the realm) go to that server's own Discord or website, linked
from its page in the launcher.

## For server teams

Servers get listed by a reviewed pull request adding their profile to
[`servers/`](servers/). A profile is a JSON file describing your server: name,
branding, gateways, where its game files come from, the optional components
and settings it offers, and how the game starts.

- [Server profile specification](docs/SPEC.md)
- [JSON Schemas](schema/)
- [Example profile and manifest](examples/)
- [Server listing](servers/), and how to get a server listed

Your files stay on your own web host. You publish a manifest next to them,
write a profile, and open a pull request. [`servers/README.md`](servers/README.md)
walks through it; in short:

```
d2pack manifest -server myserver -version 2026.10.01 -url https://files.example.com/live ./live
d2pack init -id myserver -name "My Server" -gateway play.example.com -manifest https://files.example.com/live/manifest.json
d2pack check -profile myserver.json ./live/manifest.json
```

Blizzard's base archives are always left out of a manifest. `-once` marks
files the player owns after the first install, such as maphack settings, and
`-only` builds a component's manifest from a full install. When you patch,
rebuild and re-upload the manifest; no pull request is needed.

With components, `d2pack build <plan.json>` builds every channel and
component version's manifest in one go, ready to upload. See
[`examples/slashdiablo/build.json`](examples/slashdiablo/build.json).

The launcher's Profile checker (Settings, General) checks a profile against
the specification too.

## Development

### Status

Working end to end against a local test server: install, update, components
(maphack, D2GL), declarative settings, news, ladder, multibox with D2GL box
profiles, pinned servers, adding servers by URL or a `diablo2org://add` link,
and bringing across the old SlashDiablo launcher's settings. Not yet tried against a real server, and
Play has only been tested in unit tests so far.

| Phase | |
|---|---|
| 1. Spec and skeleton | Done: spec draft 0.1, schemas, CI |
| 2. SlashDiablo on the new launcher | Done locally; needs SlashDiablo to publish manifests and add its profile |
| 3. Multi-server | Done: listing, catalog, pinning, per-server branding, add by URL |
| 4. Hardening | Update check, tagged releases, code signing and bug reports done |
| 5. Reach | Other servers, Linux |

### Building

You need Go 1.25 or newer, Node 24, and the Wails CLI at the version CI uses:

```
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.0.0-beta.26
cd frontend && npm install && cd ..
```

| Command | What it does |
|---|---|
| `wails3 dev` | Run with live reload |
| `wails3 build` | Build `bin/launcher.exe` |
| `wails3 package INSTALL_SCOPE=user` | Build a per-user installer, no admin needed |
| `go test ./internal/...` | Run the tests, including every example and listed profile |
| `go run ./cmd/listing` | Regenerate `servers/index.json` after changing `servers/` |

### Releases and code signing

Pushing a `v1.2.3` tag builds a release: the installer, `d2pack.exe` and
`SHA256SUMS.txt` go on a GitHub release. Tagged builds are code signed
with a Certum Open Source Code Signing certificate held in Certum's
SimplySign cloud, so Windows names the publisher rather than warning about
an unknown one. NSIS signs the launcher, its uninstaller and the installer
as it builds them, and CI signs `d2pack.exe` and checks every signature, and
that each is by the project's certificate, before anything is published.
Other builds aren't signed, since each signing counts against the
certificate's monthly allowance (about six per release).

Signing needs two repository secrets: `CERTUM_EMAIL` (the SimplySign login)
and `CERTUM_OTP` (the SimplySign authenticator seed, or the whole
`otpauth://` line from its pairing QR code).
[`build/windows/sign.ps1`](build/windows/sign.ps1) does the signing with
[ssign](https://github.com/Le-Syl21/ssign), and can be run by hand on
Windows with the same two set as environment variables.

### Local test environment

`testenv/dev.ps1` builds three test servers from a working
SlashDiablo install, serves them over HTTPS on 127.0.0.1:8667, and starts
the launcher against them with its own data folder and a sandbox Diablo II
folder made of hard links to your archives:

```
.\testenv\dev.ps1 -Source "C:\Games\Diablo II" -Art ..\slashdiablo-launcher\qml\assets
```

`-Art` is optional: the old launcher's `qml\assets` folder, for SlashDiablo's
key art. Your Diablo II folder is only read. Pressing Play does write the
Battle.net registry values, as a real launch would.

Setting `LAUNCHER_DEVTOOLS_PORT` opens WebView2's DevTools protocol on that
port, so a script can drive and screenshot the page.

These development settings (`LAUNCHER_LISTING_DIR`, `LAUNCHER_DEV_CA`,
`LAUNCHER_UPDATES_URL` and `LAUNCHER_DEVTOOLS_PORT`) only work in untagged
builds, such as `wails3 build` or CI's artifacts from main. A tagged release
logs and ignores them, so nothing on a player's machine can point the
launcher at another listing, trust another certificate or open its page to
other programs. `LAUNCHER_DATA_DIR` works in both: it only moves the
launcher's own folder.

### Logs and bug reports

The launcher logs to `logs\launcher.log` in its data folder
(`%LOCALAPPDATA%\diablo2org\launcher`), keeping three older files of up to
1 MB each, and writes any crash to `logs\crash.log`. Settings, General,
Bug report shows players what a report holds, then saves it as a zip:
those logs, `state.json`, the newest Diablo II crash logs (`D2*.txt`)
from each server folder, and any files a server's profile asks for in
`report.files`, with the user folder replaced by `%USERPROFILE%`.
Nothing is uploaded, unless the current server's profile sets
`report.url`: then the button sends a report holding only that server's
files there, and saves it in `reports\` if it can't (SPEC 3.4).
When the game crashes on a server with an authd login, `internal/crash`
finds the crash (Diablo II's `BlizzardError\<time>\Crash.txt`, or a
Windows exit code such as 0xC0000005) and the launcher sends a scrubbed
report to the server's authd in the background (SPEC 7.2, step 5).
After a D2R client's run on such a server, `internal/perflog` finds the
performance log it wrote and the launcher sends it, scrubbed, to that
server's authd once no game is running (SPEC 7.3, step 6).

### Layout

- `internal/spec`: parses and checks profiles, manifests and listing
  entries against the schemas in `schema/`, plus the rules a schema can't
  express.
- `internal/fetch`: the only code that touches the network. HTTPS to allowed
  hosts only, redirects included; status, size and hashes checked.
- `internal/sync`: brings a server folder in line with a manifest, never
  writing a file in place.
- `internal/install`: the base install, server folders and hard-linked
  archives.
- `internal/settings`: surgical edits to ini and BH settings files.
- `internal/launch`: Battle.net registry values and starting boxes.
- `internal/logs`, `internal/report`: the log file, crash capture and bug
  reports.
- `internal/crash`: finds a game crash and builds the report a server's
  authd takes.
- `internal/perflog`: finds a D2R client's performance log and makes it ready
  to send.
- `internal/core`: everything the launcher does, independent of the UI.
- `internal/app`: the thin services the frontend calls.
- `frontend/`: Svelte 5, TypeScript and Tailwind.
- `cmd/d2pack`, `cmd/listing`: tools for server teams and maintainers.
- `cmd/devsite`, `cmd/devserve`: the local test environment.

The screenshots in [`docs/img/`](docs/img/) are the real frontend, built
with the Wails bindings stubbed out and rendered in headless Chrome.

## Licence

[MIT](LICENSE)
