import { ServerService } from "../../bindings/github.com/diablo2org/launcher/internal/app";
import type { Part, Parts, Pick, ServerInfo } from "../../bindings/github.com/diablo2org/launcher/internal/core";
import { errorText } from "./format";

// Whether a server has parts its first install can leave out.
export function hasOptional(s: ServerInfo): boolean {
  return (s.profile?.components ?? []).some((c) => !c.required);
}

// The optional parts of a server's first install, as the player ticks them.
// Shared by the server's page and the welcome screen. The launcher works out
// what each tick changes, so conflicts go as they do in settings; nothing is
// saved until ServerData.saveParts.
export class InstallParts {
  parts = $state<Parts | null>(null);
  loading = $state(false);
  error = $state("");
  // What the last tick turned off.
  note = $state("");
  picks: Pick[] = [];

  private asked = 0;

  // newFolder: Diablo II itself is about to be installed in a new folder.
  constructor(
    public id: string,
    private newFolder = false,
  ) {}

  // Reads the sizes from the server, keeping the ticks made so far.
  async load() {
    this.loading = true;
    await this.ask(true);
    this.loading = false;
  }

  async toggle(part: Part) {
    const on = !part.on;
    const before = this.parts?.optional ?? [];
    this.picks.push({ component: part.id, version: on ? part.version : "" });
    // The tick shows at once; the rest follows.
    part.on = on;
    this.note = "";
    if (!(await this.ask(false)) || !on) return;

    const off = before.filter((b) => b.id !== part.id && b.on && !this.parts?.optional?.find((p) => p.id === b.id)?.on);
    if (off.length) this.note = `Turned off ${off.map((p) => p.name).join(", ")}, as it can't be used with ${part.name}.`;
  }

  // Asks what the ticks come to; false when a later tick has overtaken it.
  private async ask(refresh: boolean): Promise<boolean> {
    const n = ++this.asked;
    try {
      const parts = await ServerService.Parts(this.id, { picks: this.picks, refresh, newFolder: this.newFolder });
      if (n !== this.asked) return false;
      this.parts = parts;
      this.error = "";
      return true;
    } catch (err) {
      if (n === this.asked) this.error = errorText(err);
      return false;
    }
  }
}
