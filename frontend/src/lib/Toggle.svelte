<script lang="ts">
  let {
    checked,
    disabled = false,
    label,
    onchange,
  }: { checked: boolean; disabled?: boolean; label: string; onchange: (on: boolean) => unknown } = $props();

  // The switch moves as soon as it's clicked. Saving and re-reading the
  // server's state can take a second or more, and a switch that waits for
  // that feels broken. Once the save is done it shows the saved state again,
  // so a setting that failed to save flips back.
  let pending = $state<boolean | null>(null);
  const shown = $derived(pending ?? checked);

  async function toggle() {
    const on = !shown;
    pending = on;
    try {
      await onchange(on);
    } finally {
      if (pending === on) pending = null;
    }
  }
</script>

<button
  role="switch"
  aria-checked={shown}
  aria-label={label}
  {disabled}
  class="relative h-6 w-11 shrink-0 rounded-full border border-edge transition-colors disabled:opacity-40"
  class:bg-accent={shown}
  class:bg-[#1f1f1f]={!shown}
  onclick={toggle}
>
  <span
    class="absolute top-[3px] left-[3px] h-4 w-4 rounded-full bg-title shadow transition-transform"
    class:translate-x-5={shown}
  ></span>
</button>
