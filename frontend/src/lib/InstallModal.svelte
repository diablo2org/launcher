<script lang="ts">
  import { onMount, untrack } from "svelte";
  import type { ServerInfo } from "../../bindings/github.com/diablo2org/launcher/internal/core";
  import { errorText } from "./format";
  import PartsList from "./PartsList.svelte";
  import { InstallParts } from "./parts.svelte";
  import type { ServerData } from "./state.svelte";

  // Before a server's first install: its optional parts, then the download.
  let { info, data, onclose }: { info: ServerInfo; data: ServerData; onclose: () => void } = $props();

  const name = $derived(info.profile?.name ?? info.id);
  const list = untrack(() => new InstallParts(info.id));
  let saving = $state(false);

  onMount(() => {
    list.load();
  });

  async function install() {
    saving = true;
    list.error = "";
    try {
      await data.saveParts(list);
    } catch (err) {
      list.error = errorText(err);
      return;
    } finally {
      saving = false;
    }
    onclose();
    data.update();
  }

  function close() {
    if (!saving) onclose();
  }
</script>

<svelte:window onkeydown={(e) => e.key === "Escape" && close()} />

<div class="fixed inset-0 z-40 flex items-center justify-center bg-black/70" role="presentation" onclick={(e) => e.target === e.currentTarget && close()}>
  <div
    class="flex max-h-[calc(100%-48px)] w-[560px] max-w-[calc(100%-48px)] flex-col rounded border border-edge bg-[#0f0f11] shadow-[0_20px_80px_rgba(0,0,0,0.8)]"
    role="dialog"
    aria-modal="true"
    aria-label="Install {name}"
  >
    <div class="border-b border-line px-8 pt-6 pb-4">
      <h2 class="title text-[18px]">Install {name}</h2>
      <p class="mt-2 text-[12px] text-body">Tick the parts you want. You can change this later in Settings, Game.</p>
    </div>

    <div class="min-h-0 flex-1 overflow-y-auto bg-[#0f0f11] px-8 pt-2">
      <PartsList {list} {name} disabled={saving} />
    </div>

    <div class="flex justify-end gap-3 border-t border-line px-8 py-3">
      <button class="title rounded-[3px] border border-edge px-6 py-2 text-[12px] hover:border-muted disabled:opacity-45" disabled={saving} onclick={close}>Cancel</button>
      <button
        class="title rounded-[3px] bg-accent px-6 py-2 text-[12px] !text-white hover:brightness-125 disabled:opacity-45"
        disabled={list.loading || saving}
        onclick={install}
      >
        Install
      </button>
    </div>
  </div>
</div>
