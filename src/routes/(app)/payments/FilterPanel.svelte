<script lang="ts">
  import type { Snippet } from "svelte";
  import SlidersIcon from "@lucide/svelte/icons/sliders-horizontal";
  import { buttonVariants } from "$lib/components/ui/button";
  import { cn } from "$lib/utils";

  let {
    count,
    open = $bindable(false),
    children,
    footer,
  }: {
    count: number;
    open?: boolean;
    children: Snippet;
    footer: Snippet;
  } = $props();

  let root = $state<HTMLDetailsElement | null>(null);
  let summary = $state<HTMLElement | null>(null);
  let panel = $state<HTMLDivElement | null>(null);
  let maxHeight = $state<string | undefined>(undefined);

  // On a wide screen the panel hangs below the button, so it must end where the window
  // does; a phone shows it pinned to the bottom edge instead.
  function fit() {
    if (!open || !panel || !summary) return;
    if (getComputedStyle(panel).position === "fixed") {
      maxHeight = undefined;
      return;
    }
    let space = window.innerHeight - panel.getBoundingClientRect().top - 12;
    if (space < 360) {
      summary.scrollIntoView({ block: "start" });
      space = window.innerHeight - panel.getBoundingClientRect().top - 12;
    }
    maxHeight = `max(240px, calc(${space}px - var(--bottom-bar-offset)))`;
  }

  $effect(() => {
    if (open) fit();
  });

  function onKeydown(e: KeyboardEvent) {
    if (!open || e.key !== "Escape") return;
    open = false;
    summary?.focus();
  }

  function onPointerdown(e: PointerEvent) {
    if (open && e.target instanceof Node && !root?.contains(e.target)) {
      open = false;
    }
  }
</script>

<svelte:window
  onkeydown={onKeydown}
  onpointerdown={onPointerdown}
  onresize={fit}
/>

<!-- A native disclosure, so the fields stay reachable without JavaScript. The parent is `relative`. -->
<details bind:this={root} bind:open>
  <summary
    bind:this={summary}
    class={cn(
      buttonVariants({ variant: "outline" }),
      "h-10 cursor-pointer scroll-mt-16 list-none [&::-webkit-details-marker]:hidden",
    )}
  >
    <SlidersIcon aria-hidden="true" />
    Filters
    {#if count > 0}
      <span
        class="bg-primary text-primary-foreground flex size-5 items-center justify-center rounded-full text-xs tabular-nums"
      >
        {count}
        <span class="sr-only">active</span>
      </span>
    {/if}
  </summary>
  <div
    bind:this={panel}
    class="bg-popover text-popover-foreground fixed inset-x-2 bottom-[calc(var(--bottom-bar-offset)+0.5rem)] z-30 flex max-h-[min(85dvh,calc(100dvh-var(--bottom-bar-offset)-1rem))] flex-col overflow-hidden rounded-lg border shadow-lg sm:absolute sm:inset-x-auto sm:end-0 sm:top-full sm:bottom-auto sm:mt-2 sm:max-h-[70dvh] sm:w-[28rem]"
    style:max-height={maxHeight}
  >
    <div class="grid min-h-0 gap-4 overflow-y-auto p-4">
      {@render children()}
    </div>
    <div class="flex justify-end gap-2 border-t px-4 py-3">
      {@render footer()}
    </div>
  </div>
</details>
