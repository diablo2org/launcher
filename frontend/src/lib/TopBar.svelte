<script lang="ts">
  import { Browser, Window } from "@wailsio/runtime";
  import { bytes } from "./format";
  import Icon from "./Icon.svelte";
  import { app } from "./state.svelte";

  // Community goes to the server's own place: Discord first, then its forum,
  // then its website.
  const community = $derived.by(() => {
    const links = app.current?.profile?.links;
    return links?.discord || links?.forum || links?.website || "";
  });

  const onServer = $derived(app.page === "launch" || app.page === "ladder");

  // Where the desktop draws its own title bar (KDE Plasma on Wayland, see
  // kwinDecorates in main.go), its buttons are the window's, so the bar
  // leaves out its own.
  const systemFrame = new URLSearchParams(location.search).get("frame") === "system";

  // Kept in step however the window changes: this button, double-clicking
  // the bar, snapping, or Windows+Up.
  // Replies can arrive out of order, so only the newest request's counts.
  let maximised = $state(false);
  let latest = 0;
  async function checkMaximised() {
    const asked = ++latest;
    const m = await Window.IsMaximised();
    if (asked === latest) maximised = m;
  }
  checkMaximised();

  // Wails doesn't always report a maximise as a page resize, so check after
  // toggling too.
  async function toggleMaximised() {
    await Window.ToggleMaximise();
    await checkMaximised();
  }
</script>

{#snippet item(label: string, active: boolean, onclick: () => void, external = false)}
  <button
    class="no-drag title relative flex items-center gap-1.5 text-[14px] transition-colors"
    class:text-title={active}
    class:!text-dim={!active}
    class:hover:!text-muted={!active}
    aria-current={active ? "page" : undefined}
    {onclick}
  >
    {label}
    {#if external}
      <span class="opacity-40"><Icon name="out" size={12} /></span>
    {/if}
  </button>
{/snippet}

<svelte:window onresize={checkMaximised} />

<header class="drag flex h-16 shrink-0 items-center gap-10 border-b border-line pr-2 pl-8">
  {#if onServer}
    {@render item("Launch", app.page === "launch", () => (app.page = "launch"))}
    {#if app.current?.profile?.ladder}
      {@render item("Ladder", app.page === "ladder", () => (app.page = "ladder"))}
    {/if}
    {#if community}
      {@render item("Community", false, () => Browser.OpenURL(community), true)}
    {/if}
  {:else if app.page === "welcome"}
    <span class="title text-[14px]">Getting started</span>
  {:else if app.page === "catalog"}
    <span class="title text-[14px]">All servers</span>
  {:else if app.page === "install"}
    <span class="title text-[14px]">Install Diablo II</span>
  {:else}
    <span class="title text-[14px]">Profile checker</span>
  {/if}

  <div class="flex-1"></div>

  <div class="no-drag flex items-center gap-1">
    {#if app.update}
      {@const u = app.launcherUpdate}
      {#if app.updateError}
        <span class="mr-2 text-[11px] text-bad" title={app.updateError}>Launcher update failed</span>
      {/if}
      {#if u}
        <span class="title mr-2 text-[11px] !text-date" role="status">
          {u.total && u.done >= u.total ? "Starting installer…" : `Downloading ${app.update.version} · ${u.total ? Math.floor((u.done / u.total) * 100) : 0}%`}
        </span>
      {:else}
        <button
          class="title mr-2 flex h-8 items-center gap-1.5 rounded-[3px] border border-date/40 px-3 text-[11px] !text-date transition-colors hover:border-date hover:!text-title"
          title={app.update.installer
            ? `Downloads ${app.update.version} (${bytes(app.update.installer.size)}), checks it, and installs it. The launcher restarts.`
            : `Downloads ${app.update.version}. Install it as you did this one.`}
          onclick={() =>
            app.update!.installer ? app.installUpdate() : Browser.OpenURL(app.update!.download || app.update!.url)}
        >
          Launcher {app.update.version} available
          <Icon name="out" size={11} />
        </button>
      {/if}
    {/if}

    <button
      class="flex h-9 w-9 items-center justify-center rounded-[3px] text-muted transition-colors hover:bg-white/5 hover:text-title"
      title="Settings"
      aria-label="Settings"
      onclick={() => (app.settingsOpen = true)}
    >
      <Icon name="gear" size={17} />
    </button>

    {#if !systemFrame}
      <span class="mx-2 h-5 w-px bg-line" aria-hidden="true"></span>

      <button class="flex h-9 w-9 items-center justify-center rounded-[3px] text-muted hover:bg-white/5 hover:text-title" aria-label="Minimise" onclick={() => Window.Minimise()}>
        <Icon name="min" size={15} />
      </button>
      <button
        class="flex h-9 w-9 items-center justify-center rounded-[3px] text-muted hover:bg-white/5 hover:text-title"
        aria-label={maximised ? "Restore" : "Maximise"}
        onclick={toggleMaximised}
      >
        <Icon name={maximised ? "restore" : "max"} size={15} />
      </button>
      <button class="flex h-9 w-9 items-center justify-center rounded-[3px] text-muted hover:bg-bad/20 hover:text-bad" aria-label="Close" onclick={() => Window.Close()}>
        <Icon name="close" size={15} />
      </button>
    {/if}
  </div>
</header>
