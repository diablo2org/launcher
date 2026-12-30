# Server profile specification

Status: **draft 0.1**. Written with Resurgence; expect breaking changes until 1.0.

This document defines how a Diablo II private server describes itself to the
launcher: who it is, how it looks, where its game files come from, which
optional components and settings it offers, and how the game is started.

The launcher runs **no code** from a server. Everything below is declarative
data. The only executable content a server delivers is the game files it
ships, which run inside the game exactly as they would with any other
launcher.

The key words MUST, SHOULD and MAY are used as in RFC 2119.

## 1. Overview

How a server gets into the launcher:

1. **The server keeps its files on its own web host**, over HTTPS.
2. **It publishes a file manifest** next to them: every file with its size
   and SHA-256, built with `d2pack manifest`. When it patches, it rebuilds
   and re-uploads the manifest. No pull request is needed for that.
3. **It writes a server profile**: name, branding, gateways, where its
   manifests are, and optionally components, settings, news and a ladder.
   `d2pack init` writes a starter one.
4. **It opens a pull request** adding the profile to `servers/` in the
   launcher repository.
5. **The maintainers review and merge it**, and the server appears in every
   launcher.

| Document | Where it lives | Changed by |
|---|---|---|
| **Server profile** | `servers/<id>.json` in the launcher repository | Pull request |
| **File manifest** (`manifest.json`) | The server's web host | The server, whenever it patches |
| **News feed**, **ladder** | The server's web host | The server |

Because the profile is reviewed, everything in it is approved: the gateway,
which hosts files may come from, and which components exist. A compromised
web host cannot redirect players elsewhere. What it could still do is serve
different game files under the approved manifest URLs, which is the same
trust every server's own launcher relies on today.

JSON Schemas for the profile and the manifest are in [`schema/`](../schema).

## 2. Install model

Every server gets its own folder under the player's Diablo II install:

```
<Diablo II>\                  base game: d2data.mpq, d2exp.mpq, ... (never modified)
<Diablo II>\<server id>\      everything the server ships, plus links to the base archives if needed
```

- The launcher **never writes to the base install**, apart from creating the
  server folders inside it.
- Each server ships a **complete executable set** for its game version
  (`Game.exe`, every `D2*.dll`, `Storm.dll`, `Fog.dll`, `patch_d2.mpq`, ...),
  so any retail version works as the base. The launcher does not convert
  the base version; the one archive a pre-1.14 server can't read from a 1.14
  base gets a corrected copy (section 2.2).
- The base archives (`d2char`, `d2data`, `d2exp`, `d2music`, `d2sfx`,
  `d2speech`, `d2video`, `d2xmusic`, `d2xtalk`, `d2xvideo`) are **never**
  hosted by a server or the launcher. Their presence in the base folder is
  the ownership check.
- The layout is the same on Windows, macOS and Linux. On macOS and Linux the
  game runs under Wine (section 7.1).

### 2.1 Getting the base game

On first run the player picks servers, then gets Diablo II one of two ways:

- **Install Diablo II for me** (the default). The launcher runs the
  [blizzard-legacy-dl](https://github.com/jaenster/blizzard-legacy-dl) it
  ships with, which downloads Diablo II and Lord of Destruction from
  Blizzard's own CDN (about 2 GB) and builds the game folder without
  Blizzard's installer. Older versions are reached with the patches
  legacy-dl fetches from its patch source. The version is 1.14d: the ten base
  archives are the same from 1.07 to 1.14d (1.06b Classic runs on them
  too), so one base serves every server (section 2.2). An Advanced setting offers the others, with a warning when a
  picked server can't run on it: one taking `game.baseFiles` from a base of
  the other family (pre-1.14 or 1.14), or a pre-1.14 `parent` server on a
  1.14 base. Settings offers the same install later, into a new folder.
  The player enters the CD keys from their own copies, which are stored only
  inside the game's own archives, as Blizzard's installer stores them. Keys
  are tidied (spaces and hyphens removed, upper case) but not checked: nobody
  can check ownership any more. The launcher never fills in, generates,
  ships or logs a key, and takes them out of anything it writes down.
  legacy-dl takes the keys on its command line, so while the install runs
  other programs of the same user can see them in the process list; it
  offers no other way. It
  installs only into an empty or new folder, by default
  `<app data>\Diablo II` (section 10).
- **I already have Diablo II installed**: the launcher checks the folder the
  game last recorded (Windows), or one the player chooses, for the base
  archives.

### 2.2 Finding the base archives

The game only looks for archives in its working folder and its own folder,
never the parent. A profile declares how its game finds them with
`game.baseArchives`:

| Value | Meaning |
|---|---|
| `parent` | The server's own game code redirects archive loading to `..\` (as Project Diablo 2 and Path of Diablo do). The launcher does nothing extra. |
| `link` | The launcher places the base archives in the server folder as **hard links**. This needs no admin rights and no extra disk space, but only works when the server folder is on the same volume as the base install (NTFS, APFS, ext4, btrfs and so on). Otherwise the launcher offers to copy them, stating the size first. |

Tested on 1.13c with SlashDiablo's files: started from a server folder
holding hard links to all ten base archives, the game reaches the main menu
in expansion mode with BH loaded.

The launcher never writes into an existing file in place. Updates are
written to a temporary file and renamed over the old one, so a hard link is
replaced rather than written through, and the retail archive it points to
can't be changed.

**A 1.14 base with a pre-1.14 server.** Blizzard's current installer gives
1.14. Of its archives, `d2sfx.mpq` and `d2char.mpq` (the two that hold the
CD keys) have an `(attributes)` member in the 1.14 format: zlib-compressed
and with an MD5 column. A pre-1.14 `Storm.dll` can't decompress it, and
opening the archive fails at startup with "The file data is corrupt. File:
d2sfx.mpq". Servers don't ship these archives (SlashDiablo's manifests
don't), so a link alone doesn't work.
For a `link` server whose `game.version` is older than 1.14, the launcher
therefore places a corrected copy of any base archive that has a
1.14-format `(attributes)`, rather than a link. The copy is the player's own
archive with that one member's hash-table entry marked deleted; every other
byte is unchanged. The format is read from the archive itself, not
guessed from the folder or version. The base is never changed, and nothing
is downloaded. A `parent` server reads the base archives in place, so the
launcher can't do this for one.

### 2.3 Files from the player's install

A server built on a retail executable doesn't need to host it: the player's
install already has it. `game.baseFiles` names files the launcher takes from
the base install's top folder instead, each with the one SHA-256 the server
accepts:

```jsonc
"game": {
  "version": "1.14d",
  "baseArchives": "link",
  "baseFiles": [
    { "path": "Game.exe",     "sha256": "631066c1649c4ea9ffe48bf97e24c00bca1f7a6759c21150f1a79982589adaaf" },
    { "path": "patch_d2.mpq", "sha256": "043e4aa16b7699419292474b5d5502a93c83af33476cd4c71aa5c130add18da9" }
  ]
}
```

A file may also list `also`: further SHA-256s it accepts, for the same file
built differently. 1.14d's `patch_d2.mpq`, for one, is rebuilt from scratch
by each installer that makes it (Blizzard's, blizzard-legacy-dl), so their
bytes differ while their contents work the same.

On every update the launcher checks each file's SHA-256 in the base and
places it in the server folder as a hard link, or a copy when the folder is
on another volume (these files are small, so it doesn't ask). The name is
matched without regard to case (`Patch_D2.mpq`). A missing file, or one with
another hash, stops the update with an error naming it, so a player on the
wrong version is told rather than given a game that won't start. The two
hashes above are retail 1.14d (`Game.exe` 1.14.3.71). Base archives are
placed by `game.baseArchives` and can't be listed here, and a server's
manifests must not ship a file it lists.

## 3. Server profile

```jsonc
{
  "schema": 1,
  "id": "slashdiablo",
  "name": "SlashDiablo",
  "summary": "Classic 1.13c ladder with a light touch.",
  "version": 3,
  "minLauncher": "0.1.0",

  "links": { "website": "https://slashdiablo.net", "discord": "https://discord.gg/..." },

  "branding": {
    "logo":       { "url": "https://.../logo.webp",       "sha256": "..." },
    "background": { "url": "https://.../background.webp", "sha256": "..." },
    "accent": "#8f3131"
  },

  "hosts": ["files.slashdiablo.net"],

  "game": {
    "version": "1.13c",
    "expansion": true,
    "baseArchives": "link",
    "saves": "shared"
  },

  "gateways": [
    { "name": "SlashDiablo", "host": "play.slashdiablo.net", "timezone": 0, "realm": "Slash Diablo" }
  ],

  "channels": [
    { "id": "live", "name": "Live", "manifest": "https://files.slashdiablo.net/live/manifest.json" },
    { "id": "beta", "name": "PTR",  "manifest": "https://files.slashdiablo.net/ptr/manifest.json" }
  ],

  "components": [ ... ],   // section 5
  "settings":   [ ... ],   // section 6
  "recommended": { ... },  // section 6.1
  "launch":     { ... },   // section 7
  "news":   "https://slashdiablo.net/feed.json",
  "ladder": "https://slashdiablo.net/ladder.json"
}
```

### 3.1 Fields

- **`schema`** (required): profile format version. This document is `1`.
- **`id`** (required): lowercase letters, digits and `-`, 2 to 32 characters.
  It is also the server's folder name, so it MUST NOT change once published.
- **`name`**, **`summary`**: shown in the catalog and on the server tab.
- **`version`** (required): an integer the server increments on every
  change. For a server added by URL (9.1), the launcher refuses a profile
  older than one it has already seen, so an old profile can't be replayed.
- **`minLauncher`**: the oldest launcher version that understands this
  profile. Older launchers show "update the launcher to play".
- **`links`**: any of `website`, `discord`, `forum`, `wiki`, `trade`,
  `register`, `support`, `donate`, each an HTTPS URL. Every link given is a
  button on the server's launch page, in that order, and opens in the
  player's browser; hovering one shows where it goes. The launcher's
  Community tab opens `discord`, else `forum`, else `website`.
- **`branding`**:
  - `logo`: PNG or WebP, at most 512 KB, square or wide.
  - `icon`: PNG or WebP, at most 256 KB, square, for small places: the server bar and the
    catalog. Without one they show the logo, so a wide logo wants an icon.
  - `background`: JPEG or WebP, at most 3 MB, 16:9, at least 1280x720.
  - `accent`: a `#rrggbb` colour used for buttons and highlights. The launcher
    MAY adjust it for contrast.
  - `backgroundHasLogo`: set when the background art already shows the logo,
    so the launch screen doesn't draw it a second time. The logo is still
    used elsewhere, such as the server rail.
  - Images are cached, and verified when `sha256` is given. Servers cannot
    supply HTML, CSS, fonts or scripts; the layout is the same for every
    server.
- **`hosts`** (required): the only hosts the launcher will download files
  from for this server. Every URL in the profile and its manifests MUST be
  HTTPS on one of these hosts, except `links`, which open in the browser.
  Redirects are checked against the same list. Files published as GitHub
  release assets redirect from `github.com` to
  `release-assets.githubusercontent.com` (formerly
  `objects.githubusercontent.com`), so list those too; `d2pack init` does
  when the manifest URL is on `github.com`.
- **`game.version`**: `1.06b` (Classic only), `1.07`, `1.08`, `1.09b`,
  `1.09d`, `1.10f`, `1.11b`, `1.12a`, `1.13c`, `1.13d` or `1.14d`. Informational; used for display and
  for launcher features that only work on some versions. The subfolder
  install has been tested on 1.13c only.
- **`game.expansion`**: when true, `d2exp.mpq` is required in the base.
- **`game.saves`**: `shared` (default) keeps the retail `Save\` folder;
  `isolated` gives the server `<server folder>\Save\`, set through the
  registry `Save Path` at launch. Realm characters live on the server either
  way; this only matters for single player and open Battle.net.
- **`gateways`**: at least one. `realm` is the realm name written to
  `Preferred Realm`, which the game uses to pick the realm on login.
- **`channels`**: at least one. The first is the default. Players can switch
  channel per server.
- **`report.files`**: up to 16 patterns for files in the server folder to
  add to a bug report, such as logs the server's own game code writes. Paths
  follow the rules in section 4; `*` and `?` match within the last segment
  only, which must also contain a letter or digit, so `logs/*` is refused.
  Matching ignores case. Each pattern takes its 10 newest matches, each file
  is cut to its last 2 MB, and a server's patterns add at most 16 MB in all.
  Links are never followed out of the server folder. The player sees every
  file before saving a report.
- **`report.url`**, **`report.maxBytes`**: where the launcher sends this
  server's bug reports, and the largest upload it takes (default 8 MB, at
  least 256 KB, at most 25 MB). The URL MUST be on one of `hosts`. See 3.4.
- **`news`**: a [JSON Feed 1.1](https://www.jsonfeed.org/version/1.1/). See
  3.2.
- **`ladder`**: a ladder document. See 3.3.
- **`signing`**: keys the server signs its manifests with. See 4.2.
- **`recommended`**: what the server recommends, applied by one button. See
  6.1.

### 3.2 News

The launcher shows the newest 20 items of the feed. From each item it uses
`title`, `summary` (or `content_text` when there is no summary),
`date_published` and `url`. HTML content is never rendered, and `url` is
only offered as a link when it is `https`; it opens in the player's browser.
Items without a title are skipped.

### 3.3 Ladder

```jsonc
{
  "schema": 1,
  "boards": [
    {
      "id": "sc-ladder",
      "name": "Softcore",
      "entries": [
        { "rank": 1, "name": "Meanski", "class": "Sorceress", "level": 99, "title": "Queen", "status": "alive" }
      ]
    }
  ]
}
```

- **`boards`**: one per ranking, such as softcore, hardcore or expansion
  only. The launcher shows the first 200 entries of each.
- **`title`** and **`status`** are optional. `status` is free text such as
  `alive` or `dead`, shown as given.

Both are fetched only from the profile's `hosts`, and hold nothing the
launcher acts on beyond showing them.

### 3.4 Bug reports

Without `report.url`, Settings, Bug report saves a zip where the player
chooses, holding the launcher's logs and `state.json`, the newest crash logs
from every server folder, and each server's `report.files`.

With `report.url`, the same button sends the report to that server instead,
and the zip holds only what concerns it: the launcher's logs and `about.txt`,
`state.json` with only that server's entry, and that server's crash logs and
`report.files`. The player sees every file and the URL's host first, and
writes what happened and, optionally, how to reach them.

The launcher sends one `POST` to `report.url` as `multipart/form-data`:

| Part | Content |
|---|---|
| `server` | The server id. |
| `launcher` | The launcher's version. |
| `message` | What the player wrote, at most 2000 characters. May be empty. |
| `contact` | How to reach the player, at most 100 characters. May be empty. |
| `report` | The zip, as `report.zip`, `application/zip`. |

The whole upload fits in `report.maxBytes`: the launcher keeps less of the
end of each file, then leaves files out, older launcher logs first. A
redirect is refused, not followed, and the upload isn't retried.

The server answers `200` with JSON; both fields are optional:

```json
{"id": "R-0412", "message": "Thanks, we'll look into it."}
```

`id` is a reference the player is shown to quote when asking about it (at
most 64 characters), and `message` is shown beside it (at most 500). Any
other status is a failure, and `{"error": "..."}` in the body, if present,
is shown to the player. `413` and `429` are the expected ones for a report
that is too large and a player sending too many.

When a report can't be sent, the launcher saves it in `reports\` in its data
folder, keeping the newest 10, and shows the player where, so they can send
it by hand.

The endpoint is the server's to run. It takes uploads from anyone, so it
should limit how often one address can send and check the upload is a zip
before passing it on, and it should keep any credential it forwards with,
such as a Discord webhook URL, to itself: a profile is public.
[`examples/report-relay`](../examples/report-relay) is one such endpoint, a
Cloudflare Worker that posts reports to a Discord channel.

## 4. File manifest

```jsonc
{
  "schema": 1,
  "server": "slashdiablo",
  "version": "2026.09.29",
  "files": [
    {
      "path": "Game.exe",
      "size": 69632,
      "sha256": "…",
      "urls": ["https://files.slashdiablo.net/live/Game.exe"]
    },
    {
      "path": "BH_settings.cfg",
      "size": 5120,
      "sha256": "…",
      "urls": ["https://files.slashdiablo.net/live/BH_settings.cfg"],
      "mode": "once"
    },
    { "path": "old.dll", "mode": "delete" }
  ]
}
```

- **`path`**: relative to the server folder, forward slashes. It MUST NOT be
  absolute, contain `..`, a drive letter, `:` (alternate data streams) or a
  Windows reserved name (`CON`, `NUL`, `COM1`, ...). Paths are compared
  case-insensitively and MUST be unique.
- **`size`**, **`sha256`**: required unless `mode` is `delete`. The launcher
  checks both before a file is moved into place.
- **`urls`**: one or more HTTPS mirrors, tried in order, each on a host from
  the profile's `hosts`.
- **`mode`**:
  - `replace` (default): the file must match; it is downloaded whenever it is
    missing or differs.
  - `once`: downloaded only when missing. For files the player owns
    afterwards, such as maphack or renderer settings.
  - `delete`: removed if present.
    `d2pack build -previous <folder of the published manifests>` adds one
    for every file the published manifest lists and the new one doesn't,
    and keeps earlier ones, so players who skip a release lose them too.

### 4.1 How the launcher applies a manifest

1. Download the manifest from one of the profile's hosts. The last copy is
   kept, so an installed server still plays offline.
2. For each file, compare size and SHA-256 with what is on disk.
3. Download each needed file to a temporary name in the same folder. Check
   the HTTP status before writing, then check size and hash. A download cut
   short, or stopped by the player, is kept and carried on from on the next
   try or the next update, with an HTTP `Range` request; a host that doesn't
   support ranges just sends the whole file again. Hosts SHOULD support
   ranges, as most static hosts and CDNs do, so large files survive a
   dropped connection. The size and hash checks cover the whole file,
   however it arrived.
4. Rename into place. A file in use (the game is running) stops the update
   with a clear message rather than failing half way.

Each file's hash is remembered with its size and modification time, so
unchanged files aren't rehashed on every start. A file modified in the last
two seconds is always rehashed, since file times are too coarse to trust
that soon. The player can also verify a server's files, which hashes every
file again regardless, and then repairs any that differ the same way an
update would. `once` files and custom components are never verified.

Files in the server folder that no manifest lists are left alone, apart from
component switching (section 5).

### 4.2 Signed manifests

The profile is reviewed, but manifests live on the server's own web host. So
someone who breaks into that host could publish a manifest listing their own
files, and every launcher would download them. A server can prevent that by
signing its manifests:

```jsonc
"signing": { "keys": ["y/Whg2uTkYz1YmWopLQNkmiUkMynC1i0DRQVNihMlO4="] }
```

- **`signing.keys`**: one to four Ed25519 public keys, base64. More than one
  lets a server move to a new key: list both, sign with the new one, then
  drop the old one in a later profile change.
- Each manifest's signature is published beside it, at the manifest's URL
  with `.sig` added (`live/manifest.json.sig`). It is the Ed25519 signature
  of the manifest file's exact bytes, in base64 on one line.
- With keys in the profile, the launcher only uses a manifest whose
  signature is valid for one of them. A changed or unsigned manifest stops
  the update, and nothing it lists is downloaded. The copy kept for offline
  use is the last one that verified, and it is checked again against the
  profile's current keys when used.
- Without `signing`, manifests aren't signed, as before.

`d2pack keygen -out key.pem` makes a key and prints the public key for the
profile; `d2pack build -key key.pem` signs every manifest it builds, and
refuses to build without the key when the profile has keys. The private key
belongs only on the machine or CI secret that builds releases. Whoever has
it can sign manifests the launcher will trust, so it should never be on the
web host itself.

A signature proves a manifest came from the server, not that it is the
newest: a host could still serve an older signed manifest. Signing protects
against swapped files, not a server held back to an older patch.

## 5. Components

Components are optional layers the player turns on per server: a maphack, a
renderer, an HD mod. Each version of a component has its own manifest.

```jsonc
"components": [
  {
    "id": "maphack",
    "name": "Maphack",
    "kind": "bh",
    "default": "1.9.9",
    "versions": [
      { "id": "1.9.9", "manifest": "https://files.slashdiablo.net/maphack/1.9.9/manifest.json" },
      { "id": "1.9.8", "manifest": "https://files.slashdiablo.net/maphack/1.9.8/manifest.json" }
    ]
  },
  {
    "id": "d2gl",
    "name": "D2GL renderer",
    "kind": "d2gl",
    "versions": [ { "id": "1.3.3", "manifest": "…" } ],
    "flags": ["-3dfx"],
    "conflicts": ["hd"]
  }
]
```

- A component with no `default` is off until the player picks a version.
- **First install**: before a server that isn't installed yet downloads, the
  launcher lists every component that isn't `required`, with its name, the
  version it would install, what it can't be used with and its download size
  from its manifest, and a total that includes the channel and the required
  components. The player ticks the ones they want, starting from what is on:
  `default`, their own earlier choices and, under Wine, the renderer
  (section 7.1). Ticks are saved as the same choices settings changes, and
  one left as it was still follows `default`. A size that can't be read is
  shown as not known, and the player can install all the same. When the
  launcher installs Diablo II first, the first server's list comes before
  that download. A server with nothing optional has no list, and neither do
  updates and repairs.
- **Switching or turning off** a component deletes the files listed by the
  version being removed, except `once` files and files another layer still
  lists, then applies the new version. When the launcher has no record of
  installing the component (for example files from an older layout), it
  only deletes files that match one of the component's versions exactly,
  by size and SHA-256, so an edited file is never removed on a guess.
- **Custom**: every component also offers "Custom", for players running
  their own files, such as a maphack build they're testing. With Custom
  chosen, the launcher doesn't install, update, repair or remove any file a
  version of that component lists, even where another layer lists the same
  path, while the component's settings and `flags` still apply. The launcher
  warns that custom files aren't supported by the server and are used at the
  player's own risk. Choosing a version again puts the server's files back.
  `custom` is reserved and can't be used as a version id.
- **Layering**: the channel's manifest and each component's are combined in
  order: the channel first, then components in the order the profile lists
  them. When two list the same path, the later one wins. A renderer that
  ships its own `glide3x.dll` replaces the channel's while it is on, and the
  channel's comes back when it is turned off.
- **`flags`**: launch flags the component needs, added automatically while it
  is on.
- **`conflicts`**: component ids that cannot be on at the same time.
- **`required`**: the component is always on, for a server whose game code
  needs it (such as a mod that draws its menus through its own D2GL build).
  The player can pick any of its versions or Custom, but not turn it off. A
  required component needs a `default` and can't take part in `conflicts`.
- **`kind`** lets the launcher offer extra built-in behaviour for well-known
  components:
  - `d2gl`: per-box renderer profiles for multiboxing. With them on, the
    first box starts with `-config main` and the rest with `-config loader`,
    and before launch the launcher writes the player's chosen window size
    into `d2gl_main.ini` and `d2gl_loader.ini` (`[Screen]` `window_width`,
    `window_height`, `fullscreen=false`). A profile that doesn't exist yet
    starts as a copy of `d2gl.ini`.
  - `bh`: nothing extra yet; its settings are declared like any other.
  - Any other value, or none, means no extra behaviour.

## 6. Settings

Settings are declared by the server and shown in the launcher's settings
page for that server. They write to files inside the server folder only.

```jsonc
"settings": [
  {
    "id": "reveal-map",
    "label": "Reveal map",
    "group": "Maphack",
    "component": "maphack",
    "type": "bool",
    "target": { "file": "BH_settings.cfg", "format": "bh", "key": "Reveal Map" }
  },
  {
    "id": "unlock-cursor",
    "label": "Unlock cursor",
    "description": "Let the mouse leave the game window.",
    "group": "D2GL",
    "component": "d2gl",
    "type": "bool",
    "default": false,
    "target": { "file": "d2gl.ini", "format": "ini", "section": "Screen", "key": "unlock_cursor" }
  },
  {
    "id": "windowed",
    "label": "Windowed",
    "group": "Game",
    "type": "bool",
    "target": { "flag": "-w" }
  }
]
```

- **`group`**: the tab the setting appears on, such as `Maphack` or `D2GL`.
  Settings in a group called `Game` (or `General`) appear on the launcher's
  own Game tab, under the component and box options.
- **`type`**: `bool`, `choice` (with `options`), `int` (with `min`/`max`) or
  `string` (with `maxLength`).
- **`component`**: the setting is only shown, and only written, while that
  component is on.
- **`target`**, one of:
  - a file key: `file` (a path under the same rules as manifest paths),
    `format` and `key`, plus `section` for `ini` (and for `json`, where the
    key is inside an object).
  - a launch flag: `flag`, for `bool` only. The flag MUST be one of
    `launch.allowedFlags`.
- **`format`**:
  - `ini`: `key=value` lines under `[section]` headers; `;` comments.
  - `json`: a scalar in the top-level object `section` names, or at the top
    level without one, such as SGD2FreeRes's `SGD2FreeResolution.json`. Only a
    key the file already has is changed, and only its value's text.
  - `bh`: `Key: Value` lines with `//` comments. For `bool`, only the leading
    `True`/`False` is replaced, so a hotkey after it survives.
- **Editing rules**: the launcher changes only the value of the declared key,
  keeping every other line, comment and alignment. It never creates the file:
  if it is missing, the setting is shown as unavailable until the file is
  installed (a missing file usually means the component has not been
  installed yet, and creating one could stop a `once` file ever arriving).
- **Where values live**: file settings are read from and written to the file
  itself, so changes made in game or by hand show up in the launcher. Only
  flag settings are stored by the launcher.

### 6.1 Recommended settings

A server MAY say how it recommends being set up:

```jsonc
"recommended": {
  "components": { "maphack": "1.9.9", "hd": "3.0", "d2gl": "" },
  "settings":   { "windowed": false, "reveal-map": true },
  "instances": 1,
  "dep": true
}
```

The launcher then shows "Recommended settings" at the top of the Game tab,
with what it sets and one button that applies it. Nothing is applied until
the player presses it. Without the field there is no button.

- Every part is optional, but there must be at least one.
- **`components`**: a component id and one of its versions, or `""` for off.
  A required component can't be off, and components that conflict can't both
  be on.
- **`settings`**: a setting id and a value the setting allows. A setting of a
  component that is recommended off is refused.
- **`instances`**: boxes to start, from 1 to `launch.maxInstances`.
- **`dep`**: `true` turns Data Execution Prevention off for `launch.exe`, for
  the player's Windows account. Skipped on macOS and Linux. There is no undo,
  so `false` isn't allowed.

Only what is named changes. A component the player has on Custom is left
alone, and so are the settings of one that is off. A component that isn't
named is turned off only when it conflicts with one that is turned on.

Component changes are installed on the next update, as when the player makes
them. A file setting whose file or component isn't installed yet is
remembered, and written after the server's next update, or when the player
next presses Play once the file is there. It is forgotten if the player
changes that setting in the launcher, or turns its component off, before
then.

A launcher older than this field refuses the profile, as the schema allows no
fields it doesn't know, and shows the server with that error. `minLauncher`
doesn't change that, so add it only once players have had time to update.

## 7. Launch

```jsonc
"launch": {
  "exe": "Game.exe",
  "defaultFlags": ["-skiptobnet"],
  "allowedFlags": ["-w", "-3dfx", "-skip", "-skiptobnet", "-ns", "-nofixaspect", "-direct", "-txt"],
  "maxInstances": 4
}
```

- **`exe`**: path of the executable inside the server folder. Default
  `Game.exe`.
- **`defaultFlags`**: always passed, except that `-w` is dropped while a
  `d2gl` component is on, as D2GL won't start with it. A `-w` here doesn't
  make D2GL windowed: only the player's own Windowed setting does.
- **`allowedFlags`**: flags a player may toggle, as settings or on the
  advanced page. Anything else is refused, so a profile cannot smuggle in
  arguments the player did not see.
- **`maxInstances`**: upper limit for multiboxing. Default 1.
- **`setGateways`**: `false` for a server whose own game code sets the
  gateway; the launcher then writes no Battle.net values (section 8).
  Default `true`.

The launcher starts the game like this:

1. It takes a global launch lock, so two servers never launch at the same time.
2. Unless `setGateways` is `false`, it writes the server's gateways to the
   registry (section 8).
3. It sets `Save Path` when the server needs it (section 8).
4. It starts `exe` with the working folder set to the server folder.
5. It waits the player's launch delay before the next box, then releases the lock.

The launcher does not need, and does not request, administrator rights.

### 7.1 macOS and Linux

The game runs under Wine, in a prefix of the launcher's own (section 10):

- **Runtime.** On macOS, WineHQ's macOS build of Wine, downloaded on first
  run (about 185 MB) and pinned by version and SHA-256; on Apple silicon it
  runs through Rosetta 2, which the launcher offers to install. On Linux, the
  system's Wine when it is 9.0 or later and runs 32-bit programs, otherwise a
  pinned amd64 build. Play opens a setup page when Wine isn't ready.
- **Starting a box.** `wine <exe> <flags>` from the server folder, with
  `WINEDEBUG=-all,err+all` (errors only) and `WINEDLLOVERRIDES=mscoree,mshtml=`.
  With **Wine trace** on in the launcher's settings (off by default), for a
  game that hangs with nothing logged, `WINEDEBUG` is
  `-all,err+all,+seh,+loaddll,+module,+process,+thread,+timestamp` and
  `wine.log` starts a new file at 32 MiB rather than 1 MiB.
- **Renderer.** A `d2gl` component is on by default where the player hasn't
  chosen. In DirectDraw mode it gets `ddraw=n,b`; in Glide mode (`-3dfx`) the
  game loads its `glide3x.dll` itself. With no d2gl on, the game runs
  windowed (`-w`), as full screen under Wine can change the display mode.
- **Windows version.** For a `game.version` older than 1.14, Wine reports
  Windows XP to the exe: on Apple silicon, 1.13c's `Fog.dll` overflows its
  stack at start-up under Wine's default Windows 10.

### 7.2 Servers with their own login

Some realms don't take typed passwords. jaenster's d2up realm stack issues
single-use **tickets** through its login service, authd, after the player
logs in with Discord. Such a server declares it:

```jsonc
"auth": {
  "type": "authd",
  "url": "https://hf-api.diablo2.org",
  "realm": "hf-realm.diablo2.org",
  "tunnel": "wss://hf-relay.diablo2.org",
  "channel": "beta",
  "protocol": 3
},
"launch": { "setGateways": false }
```

- **`type`**: the login service. Only `authd` so far.
- **`url`**: the service's base URL, on one of the profile's `hosts`, like
  every other URL: it receives the player's refresh token.
- **`realm`**: the realm's logon address, `host` or `host:port`.
- **`tunnel`**: the relay's `wss://` URL, for a realm reached through
  jaenster's resumable tunnel. Without it the game connects directly.
- **`channel`**, **`protocol`**: the release channel and client protocol
  version the game reports to the realm.
- A server with `auth` sets the realm itself, so `launch.setGateways` must
  be `false`.

The launcher then:

1. Shows **Log in with Discord** in place of Play until the player has
   logged in. Logging in opens `<url>/start?nonce=<random>` in the player's
   browser and polls `<url>/claim?nonce=` until the login finishes there (up
   to five minutes). It keeps the answer's refresh token in the server's
   data folder (`login.json`, readable only by the player), and shows the
   Discord name. Log out forgets it.
2. On Play, asks for a fresh ticket for **each box**, just before starting
   it (`POST <url>/refresh`, the refresh token as the body). A ticket is
   single use and lives minutes, so none is ever cached or shared between
   boxes. A refresh token the service refuses (401) is forgotten, and the
   player is asked to log in again.
3. Starts each box with the login in its **environment**, never on the
   command line, following d2up's handoff contract version 1:
   `D2UP_HANDOFF=1`, `D2UP_REALM`, `D2UP_ACCOUNT`, `D2UP_TICKET`, and when
   present `D2UP_NAME`, `D2UP_CHANNEL`, `D2UP_PROTOCOL`, `D2UP_TUNNEL` and
   `D2UP_TUNNEL_TOKEN`. Any `D2UP_` variable in the launcher's own
   environment is dropped first. The game's own code reads them once and
   removes them.
4. Answers the running game when it asks for a **fresh ticket**, such as one
   whose player waited on the main menu until the first had expired. Each
   box also gets `D2UP_LAUNCHER_LINK=127.0.0.1:<port>/<secret>`: the
   launcher listens on that loopback port while it's open, and the secret (64
   hex digits) is the box's own and ends with it. The game connects and
   sends one line, `D2LINK/1 ticket <secret>`, and gets one back:
   `D2LINK/1 ok <account> <ticket> <tunnel token or ->`,
   `D2LINK/1 error loggedout` (logged out, or logged in to another account
   than the box's) or `D2LINK/1 error failed`. Lines end in a single LF.
   Anything else, or another secret, is closed without an answer. A game that
   doesn't know the variable plays on with the ticket it was started with.

5. Sends a **crash report** when the game crashes, unless the player turned
   off Settings, General, Send crash reports to the server. A box crashed
   when Diablo II's crash handler wrote a `Crash.txt` while it ran (1.14d
   writes `%TEMP%\BlizzardError\<yyyy-mm-dd hh.mm.ss>\Crash.txt`; under
   Wine, `%TEMP%` is in the Wine prefix), or, on Windows, when it exited with
   an NTSTATUS error such as `0xC0000005`. The launcher trades the refresh
   token for a download token (`POST <url>/download-token`, the refresh
   token as the body) and posts the report to `POST <url>/crash` with it as
   `Authorization: Bearer`:
   `{"id", "version", "channel", "time", "fault", "frames", "registers",
   "modules", "blizzard_frames", "files"}`, at most 1 MiB. `id` is 32 hex
   digits, the same for the same crash folder, so a crash is sent once.
   `version` is the channel manifest's version, `channel` is `auth.channel`.
   `fault`, `frames` (`Module+0xoffset`), `registers` and `blizzard_frames`
   (absolute addresses) are read from `Crash.txt`; `modules` holds the
   SHA-256 of each DLL in the server folder that a frame names. `files`
   holds the start of `Crash.txt` and the end of each log the run wrote in
   the server folder (`D2<yymmdd>.txt`, any `*.log` such as `d2gl.log`, and
   files matching `report.files`), at most 64 KiB each. Minidumps are never
   sent. Before sending, lines naming a ticket, token, refresh, password,
   secret, cookie or authorization are dropped, the user folder becomes
   `C:\Users\<user>`, and the computer's name and IP are blanked. A
   box whose end the launcher didn't see, because it was closed first, is
   checked at its next start (for a day). A report authd can't take now
   (429, 503, or no connection) waits for the next start; one it refuses
   (400, 413) is dropped. All of this runs in the background and is logged
   only to the launcher's log. Servers without `auth` get none of it.

The game side (logging on with the ticket, the tunnel) is the server's own
game code; the launcher only hands the login over.

### 7.3 Servers played with a Diablo II: Resurrected client

A server may be played with a client built on Diablo II: Resurrected rather
than `Game.exe`. The client is the server's own program, shipped by its
manifests like any other file; it reads its art from the player's own D2R
install, which the launcher never changes, and signs in to the realm with a
ticket from `auth`. A mod's client may also read the mod's game tables from
the archive another server's install holds, such as the same mod's
`Game.exe` profile:

```jsonc
"game":   { "version": "1.14d", "baseArchives": "parent" },
"launch": { "exe": "d2r-client.exe", "maxInstances": 1, "setGateways": false },
"auth":   { "type": "authd", "url": "https://hf-api.diablo2.org", "realm": "hf-realm.diablo2.org", "tunnel": "wss://hf-relay.diablo2.org" },
"d2r":    { "modServer": "hellforged", "modArchive": "hellforged.mpq" }
```

- **`d2r`** marks the server as one. `modServer` (a server id) and
  `modArchive` (a path in that server's folder) go together, and may both be
  left out for a client that plays with D2R's own tables.
- **`launch.exe`** is required and names the client. It runs one window, so
  `launch.maxInstances` is 1, and Game.exe's flags don't apply: no
  `launch.defaultFlags`, `launch.allowedFlags` or component `flags`.
- **`auth`** is required: the client only signs in with a ticket.
- **`game.baseArchives`** must be `parent` and `game.baseFiles` empty, as the
  client reads no Diablo II archives from its own folder. The player still
  needs a Diablo II folder, which holds the server's folder as usual.

D2R runs on Windows, and on macOS under Wine (CrossOver, Whisky with Game
Porting Toolkit's D3DMetal, or another 64-bit Wine). On Linux the server is
shown, and can be installed, but Play says it needs Windows or macOS. On
Windows:

1. **Settings, General** shows a **Diablo II: Resurrected folder** once one
   of the player's servers needs it. The launcher fills it in from Battle.net's
   install (the registry's `Uninstall\Diablo II Resurrected` `InstallLocation`,
   then `Program Files (x86)\Diablo II Resurrected`) or Steam's (the
   registry's `Uninstall\Steam App 2536520`, then each Steam library's
   `steamapps\common` folder that its `appmanifest_2536520.acf` names), or the
   player chooses it. A folder counts when it holds `D2R.exe`, its `Data`
   folder and `.build.info`, or (Steam's static storage) `D2R.exe` and
   `data\.build.config`; a chosen folder that doesn't is searched up to
   two folders down for one that does (a Steam library, `steamapps\common`).
2. Until that folder is set and, with `modServer`, that server is installed
   (its `modArchive` exists), the launch page says what is missing in place
   of Play.
3. The login is `modServer`'s when that server logs in through the same
   `auth.url`, so the player logs in once for both; otherwise the server's
   own.
4. **Play** asks for a fresh ticket, then starts
   `<exe> realm --server <auth.realm> --ticket-stdin` from the server's folder,
   without a console window, and writes the account and the ticket to its
   standard input, one line each, then closes it. Nothing goes on the command
   line, and no registry value is written. Its environment gets:

   | Variable | Value |
   |---|---|
   | `D2R_GAME` | The player's D2R folder. |
   | `D2R_MOD_MPQ` | `<Diablo II>\<modServer>\<modArchive>`, or `0` without a mod. |
   | `D2R_CLASSIC_DIR` | `<Diablo II>\<modServer>`, with a mod. |
   | `D2R_TUNNEL_URL`, `D2R_TUNNEL_TOKEN` | `auth.tunnel` and the login's tunnel token, when both are there. |
   | `D2R_CLIENT_CHECKED_WINDOW1300` | `1`. |

   `D2R_REALM_PASSWORD`, `D2R_REALM_GAME_PASSWORD` and the `D2R_TUNNEL`
   variables of the launcher's own environment are dropped first, as are
   the login variables of section 7.2. The client's output goes to `d2r-client.log` in the server's
   folder, replaced on each start.
5. One client runs at a time; Play while it runs says so. It runs alongside
   any `Game.exe` boxes, of `modServer` or any other server. There is no
   crash report and no fresh-ticket link for the client.
6. Sends the client's **performance log** to a server with an authd login
   once the player has stopped playing, unless they turned off Settings,
   General, Send performance logs to the server (a switch of its own, on by
   default; it needs nothing in the profile). The client writes one text
   file per run, `perf-logs\<yyyymmdd-hhmmss>-<process id>.txt` in its
   settings folder (`%USERPROFILE%\.d2r-client`, or `D2R_SETTINGS_DIR`),
   with `.part` after it while it runs and when it crashed: the PC's parts,
   graphics settings, frame times and the areas played in.
   - **Which logs.** Every server's client writes to that one folder, and the
     process in the name is the client's own, not the one the launcher
     started (the client starts itself again). So a log counts as this
     server's when the UTC time in its name is within two minutes after the
     launcher started this server's client (and before that run's end), it
     was last written during the run, and its first line names that program,
     or `d2r-client\app\` in the player's local app data, which every client
     runs through. A log no such run accounts for, a run two logs could be of,
     and runs of two servers' clients started within those two minutes of
     each other, are never sent anywhere. It goes only to the `auth.url` the run was
     played with, and only while the player who played is logged in there.
     Runs started while the switch is off are never sent, nor are those still
     waiting when it's turned off.
   - **How.** The launcher trades the refresh token for a download token, as
     for a crash report, and posts the log to `POST <url>/perf`, gzipped
     (`Content-Type: application/gzip`), at most 4 MiB and 24 MiB unpacked;
     a larger one isn't sent. Any 200 answer means the server has it, whether
     it had it before or not.
   - **What's taken out**, besides what the client leaves out itself: lines
     naming a ticket, token, password, secret, cookie, bearer or
     authorization, the player's user folder and Windows user name, and a
     last line cut short.
   - **When.** In the background at the lowest priority, never while
     `Game.exe` or a D2R client runs; pressing Play stops one being sent,
     and closing the launcher never waits for it. Runs the launcher didn't
     see end are looked at when it next starts.
   - **Answers.** 404 or 501 means the server takes no logs, and it isn't
     asked again for a day; 429, not before the next hour. 400, 415 and 422
     give the log up; 413 does too, and leaves the server alone for a day.
     Anything else, or no connection, is tried again after 5 minutes, then
     twice as long each time up to 2 hours; a log refused six times, or
     waiting for 14 days, is given up on.
   - The client's files are only read, never changed or deleted.

On macOS the same steps apply, with these differences:

1. **Settings, General** also shows a **Wine prefix for Resurrected**: the
   CrossOver, Whisky or Wine bottle Battle.net runs D2R in. The launcher
   fills it in from the bottle holding the D2R folder, or from the usual
   places (CrossOver's `Bottles`, Whisky's bottles, `~/.wine`), preferring
   one whose registry records that Battle.net has started D2R
   (`Battle.net\Launch Options\OSI`). The player may choose another.
2. Until that bottle is set, Battle.net has started D2R in it, and a Wine
   that can run D2R is installed, the launch page says what is missing.
3. **Play** starts the client in that bottle with the bottle's Wine
   (CrossOver's `wine --bottle`, Whisky's or GPTK's `wine64`), not the
   launcher's own Wine for `Game.exe`. `D2R_GAME`, `D2R_MOD_MPQ` and
   `D2R_CLASSIC_DIR` are Windows paths on Wine's drive `Z:`. The login still
   goes on standard input, never the command line.

When the listing holds both a D2R server and its `modServer`, the launcher
folds them into one: the server list shows only `modServer`, and its launch
page has a **Client** choice beside Play, **Legacy** (the server's own
`Game.exe`) or **Resurrected** (the D2R server; its profile name when there
are several). The choice is kept per server. Opening the D2R server by id,
such as from a pinned slot or a link, opens `modServer` with it chosen.

A launcher older than this section refuses a profile with `d2r`, as the
schema allows no fields it doesn't know.

## 8. Registry

Diablo II reads its Battle.net settings from the current user's registry.
These are the only values the launcher writes:

| Key | Value | Type | Written |
|---|---|---|---|
| `HKCU\Software\Battle.net\Configuration` | `Diablo II Battle.net Gateways` | `REG_MULTI_SZ` | The server's gateways, merged into the player's list. Not with `launch.setGateways: false` |
| `HKCU\Software\Blizzard Entertainment\Diablo II` | `BNETIP` | `REG_SZ` | The first gateway's host. Not with `launch.setGateways: false` |
| `HKCU\Software\Blizzard Entertainment\Diablo II` | `Preferred Realm` | `REG_SZ` | The first gateway's `realm`, when set. Not with `launch.setGateways: false` |
| `HKCU\Software\Blizzard Entertainment\Diablo II` | `Save Path` | `REG_SZ` | `<server folder>\Save\` with `game.saves: isolated`; otherwise `<base>\Save\`, only when needed (below) |

On macOS and Linux these values are written in the launcher's Wine prefix
(section 7.1), never by editing its `.reg` files, and `Save Path` is the
folder as Windows programs see it there, on drive `Z:` (for example
`Z:\Users\<name>\Library\Application Support\diablo2org\Diablo II\Save\`). The
launcher also sets `HKCU\Software\Wine\AppDefaults\<exe>` `Version` in the
prefix: `winxp` for a game older than 1.14, removed otherwise.

An isolated server writes `Save Path` on every launch. A shared server writes
`<base>\Save\` only when `Save Path` is unset or still holds an isolated
server's folder (`<base>\<server id>\Save\`). So an isolated server's folder
never stays set for the next server launched, and a `Save Path` the player
chose themselves is kept.

The gateway list is a multi-string: a header entry, the selected gateway as
a two-digit index starting at `01`, then a `host`, `timezone`, `name` triple
per gateway. The launcher keeps the gateways already in the list, replaces
any entry with the same host as one of the server's, appends the server's
gateways and selects the first of them. The existing header is kept; `1001`
is written when there is none. Tested on 1.13c: a list written this way with
header `1001` is read and the selected gateway shown in the main menu.

A server's own game code may set the gateway itself. SlashDiablo's
`SlashDiablo.dll` does, so for SlashDiablo the registry list has no visible
effect. The launcher writes it unless the profile sets
`launch.setGateways: false`, so servers without such code need nothing extra,
and servers with it can leave the player's Battle.net settings untouched.

## 9. Server listing

The listing is the set of servers shown in the launcher's catalog. It lives
in this repository under [`servers/`](../servers): each server's full
profile, as `servers/<id>.json`, added and changed by pull request.

- The file name MUST match the profile's `id`.
- A maintainer reviews and merges. Listed servers show as verified.
- `servers/index.json` holds every profile in one file, so the launcher
  needs one request for the whole listing. It is generated with
  `go run ./cmd/listing`, and CI fails when it is out of date or when any
  profile is invalid.
- The launcher fetches `servers/index.json` from this repository's default
  branch on `raw.githubusercontent.com`, so a server can be listed, changed
  or delisted without a launcher release. The last copy is kept for offline
  use, and a profile that fails its schema is shown with its error rather
  than hiding the rest.
- Routine patches need no pull request: the server rebuilds and re-uploads
  its manifests. A pull request is only needed to change the profile itself,
  such as adding a component version or changing the gateway.

### 9.1 Servers added by URL

A player MAY add a server that is not listed, for example a new server, a
test server, or a server's own development build, by pasting the URL of its
profile. The profile is then hosted by the server itself, over HTTPS.

- Such servers show as not verified: nobody has reviewed them.
- The launcher refuses a later profile with a lower `version` than one it
  has already seen.
- A server added by URL with the same `id` as a listed server is refused;
  the listed one is used.
- Removing a server added by URL forgets it; its folder is left alone.

A server can also offer a link that does the same in one click, from its
website, Discord or a README:

```
diablo2org://add?profile=<https URL of the profile, URL-encoded>
```

The installer registers the `diablo2org` scheme. Clicking a link starts the
launcher, or hands the link to the one already open and brings it to the
front. The launcher asks the player first, showing the profile's host, and
fetches nothing until they agree; the server is then added as above, opened
and pinned if there is room. A link to a listed server opens that server.
A link that isn't `add` with an https `profile` is refused with a message.

## 10. Launcher-side storage

Not part of the server contract, recorded here so server staff know what the
launcher keeps:

- `%LOCALAPPDATA%\<launcher>\` holds launcher settings, the listing and
  manifest caches, cached images and logs (`launcher.log`, and `wine.log` on
  macOS and Linux).
- The app data folder holds what the launcher installs: `Diablo II\` (a base
  game it installed), `cache\legacy-dl\` (its download, which the player
  can delete), and on macOS and Linux `runtime\wine\<version>\` and
  `prefix\` (the Wine prefix; `prefix-system\` with the system's Wine). It
  is `%LOCALAPPDATA%\diablo2org` on Windows,
  `~/Library/Application Support/diablo2org` on macOS and
  `$XDG_DATA_HOME/diablo2org` on Linux.
- Per server it stores: the chosen channel, component versions, flag
  settings, instance count, d2gl box profiles and recommended settings still
  to be written (6.1).
- For servers with an authd login, `crash\` in the launcher's folder keeps
  the ids of crash reports sent, boxes whose end it hasn't seen yet, and
  reports waiting to be sent again (7.2).
- For D2R clients on such a server, `perf\journal.json` there keeps the runs
  whose performance logs aren't sent yet (server, account, program and
  times), the names of the logs sent, and until when a server isn't asked
  (7.3).
- It stores nothing inside the base install, and nothing inside the server
  folder except what manifests and file settings write there.

## 11. Open questions

1. Loot filters: PD2 offers filters from several authors. Worth a `filters`
   section so any server can offer the same?
2. Self-update and code signing for the launcher itself: out of scope for
   this document. (Windows updates in place; on macOS and Linux an update
   opens the new package's download.)
