<script lang="ts">
  import { untrack } from "svelte";
  import { ServerService } from "../../bindings/github.com/diablo2org/launcher/internal/app";
  import type { Login, ServerInfo } from "../../bindings/github.com/diablo2org/launcher/internal/core";
  import { bytes, errorText } from "./format";
  import Icon from "./Icon.svelte";
  import InstallModal from "./InstallModal.svelte";
  import NewsList from "./NewsList.svelte";
  import ServerLinks from "./ServerLinks.svelte";
  import { hasOptional } from "./parts.svelte";
  import { app, type ServerData } from "./state.svelte";

  let { info, data }: { info: ServerInfo; data: ServerData } = $props();

  const profile = $derived(info.profile);
  const status = $derived(data.status);

  // Blocked with nothing the player can do here: only a D2R client off
  // Windows (every other block comes with a fix).
  const unplayable = $derived(!!status?.blocked && !status.fix);

  const percent = $derived(data.progress && data.progress.total > 0 ? Math.min(100, (data.progress.done / data.progress.total) * 100) : 0);
  const channels = $derived(profile?.channels ?? []);

  // Components running the player's own files, named so it's never a surprise.
  const customNames = $derived(
    (profile?.components ?? []).filter((c) => (data.choices?.components ?? {})[c.id] === "custom").map((c) => c.name),
  );

  // The one line of text beside the button.
  const message = $derived.by(() => {
    if (!app.baseReady) return "Choose your Diablo II folder in settings";
    if (loggingIn) return "Finish logging in in your browser…";
    if (data.busy === "verifying") return "Verifying files…";
    if (data.busy === "updating") return data.progress?.file ? `Updating ${data.progress.file}` : "Updating…";
    if (data.redist === "installing") return "Installing Microsoft's Visual C++ Redistributable…";
    if (data.redist === "installed") return "Installed. Press Play to start the game.";
    if (data.launched) return `${profile?.name ?? "Game"} started`;
    if (!status) return data.checking ? "Checking files…" : "";
    if (status.error) return status.error;
    // Can't run on this system (a D2R client off Windows): say so before
    // offering a download that wouldn't play.
    if (unplayable) return status.blocked;
    if (!status.installed) return `Not installed · ${bytes(status.updateBytes)} to download`;
    if (!status.upToDate) {
      return `Update available · ${status.updateFiles} ${status.updateFiles === 1 ? "file" : "files"}, ${bytes(status.updateBytes)}`;
    }
    // A D2R server without the player's D2R install or its mod's files.
    if (status.blocked) return status.blocked;
    return "Game is up to date";
  });

  // The server a blocked D2R server needs installed, when it's one the launcher knows.
  const needs = $derived(status?.fix === "server" && status.needs ? app.info(status.needs) : undefined);

  // The Client choice beside Play: the selected server's own game and the
  // other clients listed for it (AppState.clientsOf), such as a D2R client.
  const parent = $derived(app.selected);
  const clients = $derived(app.clientsOf(parent).filter((s) => s.profile));
  const clientName = (s: { profile?: { d2r?: unknown } | null }) => (s.profile?.d2r ? "Resurrected" : "Legacy");

  const action = $derived.by((): { label: string; run: () => void; disabled?: boolean } | null => {
    if (!app.baseReady)
      return {
        label: "Settings",
        run: () => {
          app.settingsTab = "General";
          app.settingsOpen = true;
        },
      };
    if (!status) return null;
    if (status.error) return { label: "Retry", run: () => data.refresh() };
    if (unplayable) return null;
    if (!status.installed) return { label: "Install", run: install };
    if (!status.upToDate) return { label: "Update", run: () => data.update() };
    if (status.blocked) {
      if (status.fix === "d2r-folder")
        return {
          label: "Settings",
          run: () => {
            app.settingsTab = "General";
            app.settingsOpen = true;
          },
        };
      // The client's own server, shown here as Legacy: switch to it to install.
      if (needs && needs.id === parent && info.id !== parent)
        return { label: `Install ${needs.profile?.name ?? needs.id} first`, run: () => app.setClient(parent, parent) };
      if (needs) return { label: `Open ${needs.profile?.name ?? needs.id}`, run: () => app.select(needs.id) };
      return { label: "Play", run: () => {}, disabled: true };
    }
    if (login?.needed && !login.loggedIn) return { label: "Log in with Discord", run: logIn };
    return { label: "Play", run: () => data.play() };
  });

  // A first install lists the server's optional parts before it starts.
  let choosing = $state(false);

  function install() {
    if (hasOptional(info)) choosing = true;
    else data.update();
  }

  // A server with its own login (docs/SPEC.md 7.2): log in once through the
  // browser; Play then asks for a fresh ticket every time.
  let login = $state<Login | null>(null);
  let loggingIn = $state(false);

  async function loadLogin(id: string) {
    try {
      login = await ServerService.Login(id);
    } catch {
      login = null;
    }
  }

  $effect(() => {
    loadLogin(info.id);
  });

  // Play fails with "log in first" when the service has dropped the login.
  // Only a new error or server reruns this, never the login it loads.
  $effect(() => {
    const id = info.id;
    if (data.error && untrack(() => login?.needed)) loadLogin(id);
  });

  async function logIn() {
    loggingIn = true;
    data.error = "";
    try {
      login = await ServerService.LogIn(info.id);
    } catch (err) {
      data.error = errorText(err);
    } finally {
      loggingIn = false;
    }
  }

  async function logOut() {
    try {
      await ServerService.LogOut(info.id);
    } catch (err) {
      data.error = errorText(err);
    }
    loadLogin(info.id);
  }

  // Close Diablo II: ends every Game.exe and Diablo II.exe, a hung one too,
  // after the player agrees. Always offered, as a hung game can linger
  // unseen.
  let confirmClose = $state(false);
  let closing = $state(false);
  let closeNote = $state("");
  let closeNoteTimer: ReturnType<typeof setTimeout> | undefined;

  async function closeGames() {
    confirmClose = false;
    closing = true;
    clearTimeout(closeNoteTimer);
    try {
      closeNote = (await ServerService.CloseGames()).message;
    } catch (err) {
      closeNote = errorText(err);
    } finally {
      closing = false;
    }
    closeNoteTimer = setTimeout(() => (closeNote = ""), 8000);
  }

  async function setChannel(channel: string) {
    try {
      await ServerService.SetChannel(info.id, channel);
    } catch (err) {
      data.error = errorText(err);
    }
    data.refresh();
  }
</script>

<div class="flex h-full">
  <div class="relative flex min-w-0 flex-1 flex-col px-12 pt-10 pb-8">
    <div class="flex flex-col items-start gap-6">
      {#if profile?.branding?.backgroundHasLogo && data.branding.background}
        <!-- The server's art already shows its logo. -->
      {:else if data.branding.logo}
        <img
          src={data.branding.logo}
          alt={profile?.name ?? ""}
          class="max-h-32 max-w-[min(520px,100%)] object-contain object-left drop-shadow-[0_4px_24px_rgba(0,0,0,0.8)]"
        />
      {:else}
        <h1 class="title text-4xl drop-shadow-[0_2px_12px_rgba(0,0,0,0.9)]">{profile?.name ?? info.id}</h1>
      {/if}
      {#if profile?.summary}
        <p class="max-w-[520px] text-[14px] text-date drop-shadow-[0_1px_6px_rgba(0,0,0,0.9)]">{profile.summary}</p>
      {/if}
      <ServerLinks links={profile?.links} />
    </div>

    <div class="flex-1"></div>

    {#if confirmClose}
      <div class="mb-4 rounded-md border border-edge bg-panel/95 p-4" role="alertdialog" aria-label="Close Diablo II">
        <p class="text-[13px] text-title">
          This ends every running Game.exe and Diablo II.exe, hung ones included, and any other program called Game.exe. A game in progress
          loses anything not yet saved.
        </p>
        <div class="mt-3 flex gap-2">
          <button class="title rounded bg-accent px-4 py-1.5 text-[12px] !text-white hover:brightness-125" onclick={closeGames}>Close them all</button>
          <button class="title rounded border border-edge px-4 py-1.5 text-[12px]" onclick={() => (confirmClose = false)}>Cancel</button>
        </div>
      </div>
    {/if}

    <div class="mb-2 flex items-center justify-end gap-3">
      {#if closeNote}
        <p class="min-w-0 truncate text-[12px] text-date drop-shadow-[0_1px_6px_rgba(0,0,0,0.9)]" role="status" title={closeNote}>{closeNote}</p>
      {/if}
      <button
        class="title flex h-7 shrink-0 items-center gap-1.5 rounded-[3px] border border-edge bg-panel/80 px-3 text-[11px] transition-colors hover:border-muted hover:!text-title disabled:opacity-60"
        title="Ends every running Diablo II, including hung ones"
        disabled={closing}
        onclick={() => (confirmClose = true)}
      >
        <span class="opacity-60"><Icon name="close" size={11} /></span>
        {closing ? "Closing…" : "Close Diablo II"}
      </button>
    </div>

    {#if data.redist === "needed" || data.redist === "installing"}
      <div class="mb-4 rounded-md border border-edge bg-panel/95 p-4" role="alertdialog" aria-label="Install the Visual C++ Redistributable">
        <p class="text-[13px] text-title">
          The game is missing a DLL, and this PC doesn't have Microsoft's Visual C++ Redistributable (x86), the most likely cause. The
          launcher can download it from Microsoft and install it. Windows will ask for your permission.
        </p>
        <div class="mt-3 flex gap-2">
          <button
            class="title rounded bg-accent px-4 py-1.5 text-[12px] !text-white hover:brightness-125 disabled:opacity-60"
            disabled={data.redist === "installing"}
            onclick={() => data.installRedist()}>{data.redist === "installing" ? "Installing…" : "Install it"}</button
          >
          {#if data.redist === "needed"}
            <button class="title rounded border border-edge px-4 py-1.5 text-[12px]" onclick={() => (data.redist = "")}>Not now</button>
          {/if}
        </div>
      </div>
    {/if}

    {#if data.copyBytes > 0}
      <div class="mb-4 rounded-md border border-edge bg-panel/95 p-4" role="alertdialog" aria-label="Copy game archives">
        <p class="text-[13px] text-title">
          The game archives can't be linked into this server's folder, so they need copying. This uses {bytes(data.copyBytes)} of disk space.
        </p>
        <div class="mt-3 flex gap-2">
          <button class="title rounded bg-accent px-4 py-1.5 text-[12px] !text-white hover:brightness-125" onclick={() => data.update(true)}>Copy and install</button>
          <button class="title rounded border border-edge px-4 py-1.5 text-[12px]" onclick={() => (data.copyBytes = 0)}>Cancel</button>
        </div>
      </div>
    {/if}

    <div class="relative overflow-hidden rounded-md border border-line bg-ink/75 shadow-[0_8px_40px_rgba(0,0,0,0.6)] backdrop-blur-sm">
      {#if data.busy === "updating"}
        <div class="absolute inset-x-0 top-0 h-1 bg-track" role="progressbar" aria-valuenow={Math.round(percent)} aria-valuemin="0" aria-valuemax="100">
          <div class="h-full bg-accent transition-[width] duration-200" style:width={`${percent}%`}></div>
        </div>
      {/if}
      <div class="flex items-center gap-6 px-6 py-5">
        <div class="min-w-0 flex-1">
          <p class="truncate text-[15px] text-title" class:!text-bad={!!status?.error || !!data.error} title={data.error || message}>
            {data.error || message}
          </p>
          {#if data.busy === "updating" && data.progress}
            <p class="mt-1 text-[12px] text-muted">{bytes(data.progress.done)} of {bytes(data.progress.total)}</p>
          {:else if customNames.length}
            <p class="mt-1 text-[12px] text-[#d9b77a]" title="Your own files; not supported by {profile?.name}. Change in Settings, Game.">
              Custom: {customNames.join(", ")}
            </p>
          {:else if login?.needed && login.loggedIn}
            <p class="mt-1 truncate text-[12px] text-muted" title="Logged in as {login.name}">
              Logged in as <span class="text-date">{login.name}</span> ·
              <button class="underline decoration-line underline-offset-2 hover:!text-title" disabled={data.busy !== ""} onclick={logOut}>Log out</button>
            </p>
          {/if}
        </div>

        {#if clients.length}
          <select
            class="h-12 w-40 shrink-0 rounded-[3px] border border-edge bg-panel px-3 text-[12px] font-bold text-title"
            aria-label="Client"
            title="Which game client to play with"
            value={info.id}
            disabled={data.busy !== "" || loggingIn}
            onchange={(e) => app.setClient(parent, e.currentTarget.value)}
          >
            {#if app.current}
              <option value={parent}>{clientName(app.current)}</option>
            {/if}
            {#each clients as c (c.id)}
              <option value={c.id}>{clients.length > 1 ? (c.profile?.name ?? c.id) : clientName(c)}</option>
            {/each}
          </select>
        {/if}

        {#if channels.length > 1 && data.choices}
          <select
            class="h-12 w-40 shrink-0 rounded-[3px] border border-edge bg-panel px-3 text-[12px] font-bold text-title"
            aria-label="Channel"
            value={data.choices.channel}
            disabled={data.busy !== ""}
            onchange={(e) => setChannel(e.currentTarget.value)}
          >
            {#each channels as ch (ch.id)}
              <option value={ch.id}>{ch.name}</option>
            {/each}
          </select>
        {/if}

        <button
          class="title h-12 min-w-56 shrink-0 whitespace-nowrap rounded-[3px] bg-accent px-8 text-[15px] tracking-wide !text-white shadow-[0_0_24px_rgba(0,0,0,0.5)] transition hover:brightness-110 disabled:opacity-60 disabled:hover:brightness-100"
          disabled={!action || action.disabled || data.busy !== "" || data.redist === "installing" || data.checking || loggingIn}
          onclick={() => action?.run()}
        >
          {#if data.busy === "updating"}
            Updating…
          {:else if data.busy === "launching"}
            Starting…
          {:else if data.busy === "verifying"}
            Verifying…
          {:else if loggingIn}
            Logging in…
          {:else}
            {action?.label ?? "…"}
          {/if}
        </button>
      </div>
    </div>
  </div>

  {#if profile?.news}
    <aside class="relative flex w-[340px] shrink-0 flex-col border-l border-line bg-ink/60 backdrop-blur-sm">
      <div class="min-h-0 flex-1">
        <NewsList {data} />
      </div>
    </aside>
  {/if}
</div>

{#if choosing}
  <InstallModal {info} {data} onclose={() => (choosing = false)} />
{/if}
