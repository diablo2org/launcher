#!/usr/bin/env python3
"""Publishes SlashDiablo's launcher manifests and news from its live files.

SlashDiablo serves its game files under https://slashdiablo.net/files/slashdiablo-patches/<folder>/,
each folder listed by its own manifest.json (name, crc). This mirrors the folders the profile uses
and builds d2pack manifests whose files still download from slashdiablo.net, leaving them under
<out>/files.diablo2.org/ to upload to R2 bucket diablo2org-files. Run it whenever SlashDiablo
patches. With --news it also converts https://slashdiablo.net/files/news.json (SlashDiablo's own
format) to the JSON Feed the launcher reads, at <out>/feed.json, for SlashDiablo to host.

    examples/slashdiablo/sync.py <work dir> <out dir> [--news]

Needs go (for d2pack, from this checkout). Files already mirrored with the right CRC aren't fetched again.
"""
import hashlib, json, os, subprocess, sys, urllib.error, urllib.parse, urllib.request, zlib
from datetime import datetime, timezone

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(os.path.dirname(HERE))
PATCHES = "https://slashdiablo.net/files/slashdiablo-patches"
NEWS = "https://slashdiablo.net/files/news.json"
FOLDERS = ["1.13c", "current", "maphack_1.9.9", "hd_3.0", "d2gl_1.3.3"]
UA = {"User-Agent": "Mozilla/5.0 (diablo2org launcher sync)"}


def get(url):
    with urllib.request.urlopen(urllib.request.Request(url, headers=UA), timeout=120) as r:
        return r.read()


def crc(path):
    with open(path, "rb") as f:
        return "%08x" % (zlib.crc32(f.read()) & 0xFFFFFFFF)


def mirror(work):
    for folder in FOLDERS:
        listing = json.loads(get(f"{PATCHES}/{folder}/manifest.json"))
        dst = os.path.join(work, folder)
        os.makedirs(dst, exist_ok=True)
        want = set()
        for f in listing["files"]:
            if f.get("deprecated"):
                continue
            name = f["name"]
            if "/" in name or "\\" in name or name.startswith("."):
                sys.exit(f"{folder}: unexpected file name {name!r}")
            want.add(name)
            path = os.path.join(dst, name)
            if os.path.exists(path) and crc(path) == f["crc"].lower().zfill(8):
                continue
            data = get(f"{PATCHES}/{folder}/{urllib.parse.quote(name)}")
            got = "%08x" % (zlib.crc32(data) & 0xFFFFFFFF)
            if got != f["crc"].lower().zfill(8) and not f.get("ignore_crc"):
                sys.exit(f"{folder}/{name}: CRC {got}, its manifest says {f['crc']}")
            with open(path, "wb") as out:
                out.write(data)
            print(f"fetched {folder}/{name}")
        for name in os.listdir(dst):
            if name not in want:
                os.remove(os.path.join(dst, name))


def news_feed():
    items = []
    for n in json.loads(get(NEWS)):
        title = (n.get("title") or "").strip()
        if not title:
            continue
        key = f"{title}|{n.get('date', '')}|{n.get('year', '')}"
        item = {"id": "slashdiablo-" + hashlib.sha256(key.encode()).hexdigest()[:16], "title": title,
                "content_text": (n.get("text") or "").strip(), "url": "https://slashdiablo.net"}
        try:
            d = datetime.strptime(f"{n.get('date', '').strip()} {n.get('year', '').strip()}", "%d %B %Y")
            item["date_published"] = d.replace(tzinfo=timezone.utc).isoformat()
        except ValueError:
            pass
        items.append(item)
    return {"version": "https://jsonfeed.org/version/1.1", "title": "SlashDiablo",
            "home_page_url": "https://slashdiablo.net", "items": items[:20]}


def previous(prev, profile):
    p = json.load(open(profile))
    urls = [c["manifest"] for c in p["channels"]] + [v["manifest"] for c in p.get("components", []) for v in c["versions"]]
    for u in urls:
        parts = urllib.parse.urlsplit(u)
        dst = os.path.join(prev, parts.hostname, parts.path.lstrip("/"))
        try:
            data = get(u)
        except urllib.error.HTTPError as e:
            if e.code == 404:
                continue
            raise
        os.makedirs(os.path.dirname(dst), exist_ok=True)
        open(dst, "wb").write(data)


def main():
    work, out = (os.path.abspath(a) for a in sys.argv[1:3])
    profile = os.path.join(ROOT, "servers", "slashdiablo.json")
    mirror(os.path.join(work, "patches"))

    # HTML is left out: SlashDiablo's Cloudflare rewrites HTML responses (License.html arrives
    # changed), so its hash would never match. The game doesn't need any of it.
    src = lambda f: {"folder": os.path.join(work, "patches", f), "files": f"{PATCHES}/{f}/"}
    plan = {"profile": profile, "exclude": ["manifest.json", "*.html"], "manifests": [
        {"channel": "live", "source": [src("1.13c"), src("current")]},
        {"component": "maphack", "version": "1.9.9", "source": [src("maphack_1.9.9")], "once": ["BH_settings.cfg"]},
        {"component": "hd", "version": "3.0", "source": [src("hd_3.0")]},
        {"component": "d2gl", "version": "1.3.3", "source": [src("d2gl_1.3.3")]},
    ]}
    plan_file = os.path.join(work, "build.json")
    json.dump(plan, open(plan_file, "w"), indent=2)

    prev = os.path.join(work, "previous")
    subprocess.run(["rm", "-rf", prev, out], check=True)
    previous(prev, profile)
    version = datetime.now(timezone.utc).strftime("%Y.%m.%d")
    subprocess.run(["go", "run", "./cmd/d2pack", "build", "-version", version, "-out", out,
                    "-previous", prev, plan_file], cwd=ROOT, check=True)

    if "--news" in sys.argv:
        feed = os.path.join(out, "feed.json")
        json.dump(news_feed(), open(feed, "w"), indent=2)
        print("wrote", feed)


if __name__ == "__main__":
    main()
