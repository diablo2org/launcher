<script lang="ts">
  import AddLinkModal from "./lib/AddLinkModal.svelte";
  import Catalog from "./lib/Catalog.svelte";
  import GetDiablo from "./lib/GetDiablo.svelte";
  import LadderView from "./lib/LadderView.svelte";
  import LaunchView from "./lib/LaunchView.svelte";
  import ProfileChecker from "./lib/ProfileChecker.svelte";
  import Rail from "./lib/Rail.svelte";
  import SettingsModal from "./lib/SettingsModal.svelte";
  import TopBar from "./lib/TopBar.svelte";
  import Welcome from "./lib/Welcome.svelte";
  import WineSetupPage from "./lib/WineSetupPage.svelte";
  import { app } from "./lib/state.svelte";
  import { fade } from "svelte/transition";
  import logo from "./assets/logo.png";

  app.load();

  // The logo shows while the first overview loads, for at least a moment so it
  // doesn't flash.
  let splashHeld = $state(true);
  setTimeout(() => (splashHeld = false), 700);
  const showSplash = $derived(splashHeld || (!app.overview && !app.error));

  // Every server that has been shown keeps its background layer, so switching
  // crossfades rather than flashing to black while an image decodes.
  const layers = $derived([...new Set([...app.favourites, app.selected].filter(Boolean))]);
  const showBackground = $derived(app.page === "launch" || app.page === "ladder");

  function onKeydown(e: KeyboardEvent) {
    if ((e.ctrlKey || e.metaKey) && ["1", "2", "3"].includes(e.key)) {
      e.preventDefault();
      app.selectFavourite(Number(e.key) - 1);
    }
  }
</script>

<svelte:window onkeydown={onKeydown} />

<div class="relative flex h-full overflow-hidden bg-ink">
  {#each layers as id (id)}
    {@const data = app.server(id)}
    {@const accent = app.info(id)?.profile?.branding?.accent}
    <div
      class="pointer-events-none absolute inset-0 transition-opacity duration-500"
      class:opacity-0={!(showBackground && app.selected === id)}
      aria-hidden="true"
    >
      {#if data.branding.background}
        <div class="absolute inset-0 bg-cover bg-center" style:background-image={`url(${data.branding.background})`}></div>
      {:else}
        <div
          class="absolute inset-0"
          style:background={`radial-gradient(ellipse at 35% 30%, ${accent || "#5c0202"}33 0%, transparent 60%)`}
        ></div>
      {/if}
      <div class="absolute inset-0 bg-gradient-to-t from-ink/80 via-transparent to-ink/40"></div>
    </div>
  {/each}

  {#if app.page !== "welcome"}
    <Rail />
  {/if}

  <!-- A server's accent only applies on its own pages; the catalog and tools keep the launcher's. -->
  <div
    class="relative flex min-w-0 flex-1 flex-col"
    style:--color-accent={(showBackground && app.current?.profile?.branding?.accent) || undefined}
  >
    <TopBar />

    <main class="min-h-0 flex-1">
      {#if app.error}
        <p class="mx-8 mt-4 rounded border border-bad/50 bg-panel/90 p-3 text-[12px] text-bad" role="alert">{app.error}</p>
      {/if}

      {#if app.page === "welcome"}
        <Welcome />
      {:else if app.page === "catalog"}
        <Catalog />
      {:else if app.page === "checker"}
        <ProfileChecker />
      {:else if app.page === "wine"}
        <WineSetupPage />
      {:else if app.page === "install"}
        <div class="h-full overflow-y-auto px-10 pt-8 pb-10">
          <div class="mx-auto max-w-3xl">
          <GetDiablo
            fromSettings
            picked={app.favourites.map((id) => app.info(id)).filter((s) => s !== undefined)}
            onBack={() => (app.page = app.selected ? "launch" : "catalog")}
            onFinish={async () => {
              app.page = app.selected ? "launch" : "catalog";
            }}
          />
          </div>
        </div>
      {:else if app.current?.profile}
        {#key app.selected}
          {#if app.page === "ladder"}
            <LadderView data={app.server(app.selected)} />
          {:else}
            <LaunchView info={app.current} data={app.server(app.selected)} />
          {/if}
        {/key}
      {:else if app.current?.error}
        <p class="mx-8 mt-6 rounded border border-bad/50 bg-panel/90 p-4 text-[13px] text-bad">{app.current.error}</p>
      {:else if !app.overview}
        <p class="px-8 pt-6 text-body">Loading…</p>
      {/if}
    </main>
  </div>

  {#if app.settingsOpen}
    <SettingsModal />
  {/if}

  {#if app.link}
    <AddLinkModal />
  {/if}

  {#if showSplash}
    <div class="absolute inset-0 z-50 flex items-center justify-center bg-ink" out:fade={{ duration: 350 }} aria-hidden="true">
      <img src={logo} alt="" class="h-40 w-40 animate-pulse select-none" draggable="false" />
    </div>
  {/if}
</div>
