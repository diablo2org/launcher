import { Events } from "@wailsio/runtime";
import {
  ServerService,
  type Branding,
  type LinkRequest,
  type Overview,
  type UpdateProgress,
} from "../../bindings/github.com/diablo2org/launcher/internal/app";
import type {
  Choices,
  Ladder,
  NewsItem,
  ServerInfo,
  SettingValue,
  Status,
} from "../../bindings/github.com/diablo2org/launcher/internal/core";
import type { Release } from "../../bindings/github.com/diablo2org/launcher/internal/updates";
import { errorText } from "./format";
import type { InstallParts } from "./parts.svelte";

export type Page = "welcome" | "launch" | "ladder" | "catalog" | "checker" | "wine" | "install";

// The last server shown is a convenience for this machine only, so it lives
// in the webview's storage, which can be unavailable.
const lastServerKey = "launcher.lastServer";

function remembered(): string {
  try {
    return localStorage.getItem(lastServerKey) ?? "";
  } catch {
    return "";
  }
}

// The client chosen for each server with more than one (AppState.clientFor).
const clientsKey = "clients";

function rememberedClients(): Record<string, string> {
  try {
    return JSON.parse(localStorage.getItem(clientsKey) ?? "{}") ?? {};
  } catch {
    return {};
  }
}

function remember(id: string) {
  try {
    localStorage.setItem(lastServerKey, id);
  } catch {
    // Not remembering is fine.
  }
}

// Everything the launcher shows for one server. Kept per server so switching
// between pinned servers shows the last known state at once and refreshes
// in the background.
export class ServerData {
  branding = $state<Branding>({ logo: "", icon: "", background: "" });
  status = $state<Status | null>(null);
  news = $state<NewsItem[] | null>(null);
  ladder = $state<Ladder | null>(null);
  choices = $state<Choices | null>(null);
  settings = $state<SettingValue[]>([]);

  checking = $state(false);
  busy = $state<"" | "updating" | "launching" | "verifying">("");
  progress = $state<{ done: number; total: number; file: string } | null>(null);
  error = $state("");
  newsError = $state("");
  ladderError = $state("");
  copyBytes = $state(0);
  launched = $state(false);
  // Play failed over a missing DLL, and Microsoft's Visual C++ Redistributable
  // isn't installed: the launch page offers to install it.
  redist = $state<"" | "needed" | "installing" | "installed">("");

  constructor(public id: string) {}

  // `quiet` refreshes without "checking" the launch button off, for the
  // background rechecks.
  async refresh(quiet = false) {
    if (!quiet) this.checking = true;
    try {
      const [status, choices, settings] = await Promise.all([
        ServerService.Status(this.id),
        ServerService.Choices(this.id),
        ServerService.Settings(this.id),
      ]);
      this.status = status;
      this.choices = choices;
      this.settings = settings ?? [];
    } catch (err) {
      // A background recheck that fails keeps what is shown; the next one tries again.
      if (!quiet) this.error = errorText(err);
    } finally {
      if (!quiet) this.checking = false;
    }
  }

  async loadBranding() {
    this.branding = await ServerService.Branding(this.id);
  }

  async loadNews() {
    try {
      this.news = (await ServerService.News(this.id)) ?? [];
      this.newsError = "";
    } catch (err) {
      this.newsError = errorText(err);
    }
  }

  async loadLadder() {
    try {
      this.ladder = await ServerService.Ladder(this.id);
      this.ladderError = "";
    } catch (err) {
      this.ladderError = errorText(err);
    }
  }

  // Saves what the player picked for the first install, and shows it at once:
  // the settings page and the download's total are read before the next
  // refresh. Throws when it can't be saved.
  async saveParts(list: InstallParts) {
    await ServerService.SetParts(this.id, list.picks);
    this.choices = await ServerService.Choices(this.id);
    if (this.status && list.parts) this.status = { ...this.status, updateBytes: list.parts.bytes };
  }

  async update(allowCopy = false) {
    this.error = "";
    this.copyBytes = 0;
    this.busy = "updating";
    this.progress = { done: 0, total: this.status?.updateBytes ?? 0, file: "" };
    try {
      const result = await ServerService.Update(this.id, allowCopy);
      if (result.needsCopy) this.copyBytes = result.copyBytes;
      else if (!result.ok) this.error = result.error;
    } finally {
      this.busy = "";
      this.progress = null;
      await this.refresh();
    }
  }

  // Hashes every file again, then repairs any that differ. Returns what it
  // found, for the player.
  async verify(): Promise<string> {
    this.error = "";
    this.busy = "verifying";
    let status: Status;
    try {
      status = await ServerService.Verify(this.id);
    } finally {
      this.busy = "";
    }
    this.status = status;

    if (status.error) return status.error;
    if (status.upToDate) return "Every file is correct.";

    const n = status.updateFiles;
    await this.update();
    if (this.error || this.copyBytes > 0) return `${n} ${n === 1 ? "file needs" : "files need"} repairing; see the launch page.`;
    return `Repaired ${n} ${n === 1 ? "file" : "files"}.`;
  }

  // Installs Microsoft's Visual C++ Redistributable; Windows asks the player.
  async installRedist() {
    this.error = "";
    this.redist = "installing";
    try {
      await ServerService.InstallRedist();
      this.redist = "installed";
    } catch (err) {
      this.error = errorText(err);
      this.redist = "needed";
    }
  }

  async play() {
    this.error = "";
    this.redist = "";
    // Under Wine, an unset or outdated Wine is set up first, on its own page.
    if (app.overview?.wine?.needed) {
      try {
        const wine = await ServerService.WineStatus();
        if (!wine.ready) {
          app.page = "wine";
          return;
        }
      } catch (err) {
        this.error = errorText(err);
        return;
      }
    }

    this.busy = "launching";
    try {
      await ServerService.Play(this.id);
      this.launched = true;
      setTimeout(() => (this.launched = false), 5000);
    } catch (err) {
      this.error = errorText(err);
      if (await ServerService.NeedsRedist(this.id).catch(() => false)) this.redist = "needed";
    } finally {
      this.busy = "";
    }
  }
}

class AppState {
  overview = $state<Overview | null>(null);
  selected = $state("");
  page = $state<Page>("launch");
  settingsOpen = $state(false);
  // The tab Settings opens on, when something opens it for a reason ("General"
  // for the Diablo II folder); "" for its usual one.
  settingsTab = $state("");
  version = $state("");
  update = $state<Release | null>(null);
  // The new launcher's download, while it's under way.
  launcherUpdate = $state<{ done: number; total: number } | null>(null);
  updateError = $state("");
  error = $state("");
  // A diablo2org:// link waiting for the player to agree to it.
  link = $state<LinkRequest | null>(null);

  // The client chosen per server: the server's own id, or one of clientsOf.
  clients = $state<Record<string, string>>(rememberedClients());

  private data = new Map<string, ServerData>();

  constructor() {
    Events.On("update:progress", (ev: { data: UpdateProgress }) => {
      const p = ev.data.progress;
      this.server(ev.data.server).progress = { done: p.done, total: p.total, file: p.file };
    });
    Events.On("launcher:update", (ev: { data: { done: number; total: number } }) => {
      this.launcherUpdate = ev.data;
    });
    Events.On("link", () => this.checkLink());
    // A server's update can land while the launcher sits open on it: look
    // again when the window comes back to the front, and every few minutes.
    window.addEventListener("focus", () => this.recheck(30_000));
    document.addEventListener("visibilitychange", () => {
      if (document.visibilityState === "visible") this.recheck(30_000);
    });
    setInterval(() => this.recheck(0), 5 * 60_000);
  }

  private lastRecheck = Date.now();
  private lastLauncherCheck = Date.now();

  // Checks the shown server for an update again, unless it is busy or was
  // checked within the last `minGap` milliseconds.
  private recheck(minGap: number) {
    // The launcher's own release too, but at most every 30 minutes: GitHub
    // allows an address 60 unsigned API calls an hour.
    if (!this.update && Date.now() - this.lastLauncherCheck >= 30 * 60_000) {
      this.lastLauncherCheck = Date.now();
      ServerService.CheckForUpdate().then((r) => (this.update = r ?? this.update));
    }
    if (Date.now() - this.lastRecheck < minGap) return;
    const d = this.selected ? this.data.get(this.selected) : undefined;
    if (!d || d.busy || d.checking) return;
    this.lastRecheck = Date.now();
    d.refresh(true);
  }

  private linkCheck: Promise<void> = Promise.resolve();

  // Shows the next link the launcher was started with or sent. Checks run one
  // after another, so an older answer can't replace a newer link; while a
  // dialog is open, or the welcome screen is up, links wait in the backend.
  checkLink(): Promise<void> {
    this.linkCheck = this.linkCheck.then(() => this.takeLink()).catch(() => {});
    return this.linkCheck;
  }

  private async takeLink() {
    if (!this.overview || this.page === "welcome" || this.link) return;
    const req = await ServerService.PendingLink();
    if (req) this.link = req;
  }

  // Closes req's dialog if it is still the one shown, then shows the next.
  closeLink(req: LinkRequest) {
    if (this.link !== req) return;
    this.link = null;
    this.checkLink();
  }

  // Adds the server a link named, once the player has agreed; returns an
  // error message, or "" on success.
  async addFromLink(profileURL: string): Promise<string> {
    try {
      const id = await ServerService.AddFromLink(profileURL);
      this.overview = await ServerService.Overview();
      this.select(id);
      return "";
    } catch (err) {
      return errorText(err);
    }
  }

  get servers(): ServerInfo[] {
    return this.overview?.servers ?? [];
  }

  get favourites(): string[] {
    return this.overview?.favourites ?? [];
  }

  get current(): ServerInfo | undefined {
    return this.servers.find((s) => s.id === this.selected);
  }

  get baseReady(): boolean {
    const o = this.overview;
    return !!o && o.base !== "" && !o.baseError && (o.report?.missing ?? []).length === 0;
  }

  // A listed D2R server (docs/SPEC.md 7.3) whose modServer is also listed is
  // another client of that server: its launch page offers it as a Client
  // choice beside Play, and the server list doesn't show it on its own.
  clientsOf(id: string): ServerInfo[] {
    return this.servers.filter((s) => s.id !== id && s.profile?.d2r?.modServer === id);
  }

  folded(s: ServerInfo): boolean {
    const mod = s.profile?.d2r?.modServer;
    return !!mod && mod !== s.id && !!this.info(mod)?.profile;
  }

  // The server whose files and Play the launch page of id shows: id itself,
  // or the client chosen for it.
  clientFor(id: string): string {
    const c = this.clients[id];
    return c && this.clientsOf(id).some((s) => s.id === c && s.profile) ? c : id;
  }

  setClient(id: string, client: string) {
    this.rememberClient(id, client);
    const shown = this.clientFor(id);
    if (!this.warmed.has(shown)) this.warm(shown);
    else this.server(shown).refresh();
  }

  private rememberClient(id: string, client: string) {
    this.clients = { ...this.clients, [id]: client };
    try {
      localStorage.setItem(clientsKey, JSON.stringify(this.clients));
    } catch {
      // Not remembering is fine.
    }
  }

  info(id: string): ServerInfo | undefined {
    return this.servers.find((s) => s.id === id);
  }

  server(id: string): ServerData {
    let d = this.data.get(id);
    if (!d) {
      d = new ServerData(id);
      this.data.set(id, d);
    }
    return d;
  }

  async load() {
    try {
      const [overview, version] = await Promise.all([ServerService.Overview(), ServerService.Version()]);
      this.overview = overview;
      this.version = version;
      this.error = "";
    } catch (err) {
      this.error = errorText(err);
      return;
    }

    if (this.overview.firstRun) {
      this.page = "welcome";
    } else if (this.selected === "" || !this.info(this.selected)) {
      // Reopen on the server used last, else the first pinned one.
      const last = remembered();
      const first = last && this.info(last)?.profile ? last : this.favourites[0];
      if (first) {
        this.select(first);
      } else {
        this.page = "catalog";
      }
    }

    // Warm every pinned server so switching is instant.
    for (const id of this.favourites) {
      this.warm(id);
      if (this.clientFor(id) !== id) this.warm(this.clientFor(id));
    }

    ServerService.CheckForUpdate().then((r) => (this.update = r ?? null));
    this.checkLink();
  }

  private warmed = new Set<string>();

  warm(id: string) {
    if (this.warmed.has(id) || !this.info(id)?.profile) return;
    this.warmed.add(id);

    const d = this.server(id);
    d.loadBranding();
    d.loadNews();
    d.refresh();
  }

  select(id: string) {
    // Another client of a listed server opens as that server, with it chosen.
    const s = this.info(id);
    if (s && this.folded(s)) {
      const mod = s.profile!.d2r!.modServer!;
      this.rememberClient(mod, id);
      id = mod;
    }
    this.selected = id;
    remember(id);
    if (this.page !== "launch" && this.page !== "ladder") this.page = "launch";

    for (const shown of new Set([id, this.clientFor(id)])) {
      if (!this.warmed.has(shown)) {
        this.warm(shown);
      } else {
        // Already shown once: refresh quietly behind the cached view.
        this.server(shown).refresh();
      }
    }
  }

  // Pins the servers picked on the welcome screen and opens the first, or the
  // catalog when none were picked.
  async finishWelcome(pins: string[]) {
    try {
      await ServerService.FinishWelcome(pins);
      this.overview = await ServerService.Overview();
      this.error = "";
    } catch (err) {
      this.error = errorText(err);
      return;
    }

    for (const id of this.favourites) this.warm(id);
    // The reloaded list may not have it, if the listing failed to load.
    if (pins.length && this.info(pins[0])?.profile) this.select(pins[0]);
    else this.page = "catalog";
    this.checkLink();
  }

  // Switch to the nth pinned server, for Ctrl+1..3.
  selectFavourite(n: number) {
    const id = this.favourites[n];
    if (id) this.select(id);
  }

  async setFavourite(id: string, on: boolean) {
    try {
      await ServerService.SetFavourite(id, on);
      this.error = "";
    } catch (err) {
      this.error = errorText(err);
    }
    this.overview = await ServerService.Overview();
    if (on) this.warm(id);
  }

  // Moves a pinned server from one slot to another. The rail updates straight
  // away; the new order is then saved, and put back if saving fails.
  async moveFavourite(from: number, to: number) {
    const o = this.overview;
    if (!o || from === to) return;

    const before = [...(o.favourites ?? [])];
    const after = [...before];
    const [moved] = after.splice(from, 1);
    after.splice(to, 0, moved);
    o.favourites = after;

    try {
      await ServerService.SetFavouriteOrder(after);
      this.error = "";
    } catch (err) {
      o.favourites = before;
      this.error = errorText(err);
    }
  }

  // Adds a server by URL; returns an error message, or "" on success.
  async addServer(profileURL: string): Promise<string> {
    try {
      const id = await ServerService.AddServer(profileURL);
      this.overview = await ServerService.Overview();
      this.select(id);
      return "";
    } catch (err) {
      return errorText(err);
    }
  }

  async removeServer(id: string) {
    try {
      await ServerService.RemoveServer(id);
      this.error = "";
    } catch (err) {
      this.error = errorText(err);
    }
    this.overview = await ServerService.Overview();
    if (this.selected === id) {
      this.selected = "";
      this.page = "catalog";
    }
  }

  // Downloads and starts the new launcher's installer. On success the
  // launcher closes, so this only returns on failure.
  async installUpdate() {
    this.updateError = "";
    this.launcherUpdate = { done: 0, total: this.update?.installer?.size ?? 0 };
    try {
      await ServerService.InstallUpdate();
    } catch (err) {
      this.updateError = errorText(err);
      this.launcherUpdate = null;
    }
  }

  // Wine is set up: back to the server the player was on.
  async wineReady() {
    try {
      this.overview = await ServerService.Overview();
    } catch (err) {
      this.error = errorText(err);
    }
    this.leaveWineSetup();
  }

  leaveWineSetup() {
    if (this.selected && this.info(this.selected)?.profile) this.page = "launch";
    else this.page = "catalog";
  }

  // The Diablo II: Resurrected folder, for servers played with a D2R client.
  async chooseD2R() {
    try {
      this.overview = await ServerService.ChooseD2R();
      this.error = "";
      for (const id of this.favourites) this.server(id).refresh();
    } catch (err) {
      this.error = errorText(err);
    }
  }

  async chooseBase() {
    try {
      this.overview = await ServerService.ChooseBase();
      this.error = "";
      for (const id of this.favourites) this.server(id).refresh();
    } catch (err) {
      this.error = errorText(err);
    }
  }
}

export const app = new AppState();
