<script lang="ts">
  import type { Part } from "../../bindings/github.com/diablo2org/launcher/internal/core";
  import { bytes } from "./format";
  import Icon from "./Icon.svelte";
  import type { InstallParts } from "./parts.svelte";
  import { app } from "./state.svelte";

  // A first install's optional parts, each with a tick box and its size, and
  // the total, which follows the ticks.
  let { list, name, disabled = false }: { list: InstallParts; name: string; disabled?: boolean } = $props();

  const parts = $derived(list.parts);
  const total = $derived.by(() => {
    if (!parts) return "";
    if (!parts.unknown) return bytes(parts.bytes);
    return parts.bytes > 0 ? `At least ${bytes(parts.bytes)}` : "Size not known";
  });
  const sizesMissing = $derived(!!parts && (parts.unknown || (parts.optional ?? []).some((p) => p.unknown)));

  function about(p: Part): string {
    const out = [p.version === "custom" ? "Your own files" : `Version ${p.version}`];
    if (p.conflicts?.length) out.push(`Can't be used with ${p.conflicts.join(", ")}`);
    if (p.kind === "d2gl" && app.overview?.wine?.needed) out.push("Recommended on this system");
    return out.join(" · ");
  }
</script>

{#if parts}
  <ul>
    {#each parts.optional ?? [] as p (p.id)}
      <li class="border-b border-line last:border-b-0">
        <button
          role="checkbox"
          aria-checked={p.on}
          class="group flex w-full items-center gap-4 py-3 text-left"
          disabled={disabled || list.loading}
          onclick={() => list.toggle(p)}
        >
          <span
            class={[
              "flex h-5 w-5 shrink-0 items-center justify-center rounded-[3px] border transition-colors",
              p.on ? "border-accent bg-accent" : "border-edge group-hover:border-muted",
            ]}
          >
            {#if p.on}<Icon name="check" size={12} />{/if}
          </span>
          <span class="min-w-0 flex-1" class:opacity-60={!p.on}>
            <span class="title block truncate text-[13px]" title={p.name}>{p.name}</span>
            <span class="mt-0.5 block text-[11px] text-muted">{about(p)}</span>
          </span>
          <span class="shrink-0 text-[12px]" class:text-date={p.on} class:text-muted={!p.on}>
            {p.version === "custom" ? "No download" : p.unknown ? "Size not known" : bytes(p.bytes)}
          </span>
        </button>
      </li>
    {/each}
  </ul>

  <!-- Stays in view when a long list scrolls, on the parent's background. -->
  <div class="sticky bottom-0 flex items-baseline gap-4 border-t border-line bg-inherit py-3">
    <p class="min-w-0 flex-1 text-[12px] text-body">Total download, with the files {name} always needs</p>
    <p class="title shrink-0 text-[15px]" aria-live="polite">{total}</p>
  </div>
{:else if list.loading}
  <p class="py-4 text-[12px] text-muted">Checking sizes…</p>
{/if}

{#if list.note}
  <p class="pb-3 text-[12px] text-date" role="status">{list.note}</p>
{/if}
{#if list.error}
  <p class="pb-3 text-[12px] text-bad" role="alert">{list.error}</p>
{/if}
{#if sizesMissing || (!parts && !list.loading)}
  <div class="flex items-center gap-4 pb-3">
    <p class="min-w-0 flex-1 text-[12px] text-date">Some sizes couldn't be read. Check your connection, or install without them.</p>
    <button
      class="title shrink-0 rounded-[3px] border border-edge px-4 py-1.5 text-[12px] hover:border-muted disabled:opacity-45"
      disabled={disabled || list.loading}
      onclick={() => list.load()}
    >
      {list.loading ? "Checking…" : "Check again"}
    </button>
  </div>
{/if}
