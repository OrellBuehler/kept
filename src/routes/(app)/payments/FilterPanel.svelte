<script lang="ts">
  import type { Snippet } from "svelte";
  import SlidersIcon from "@lucide/svelte/icons/sliders-horizontal";
  import { buttonVariants } from "$lib/components/ui/button";
  import { cn } from "$lib/utils";

  let {
    count,
    open = $bindable(false),
    children,
  }: {
    count: number;
    open?: boolean;
    children: Snippet;
  } = $props();

  let root = $state<HTMLDetailsElement | null>(null);
  let summary = $state<HTMLElement | null>(null);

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

<svelte:window onkeydown={onKeydown} onpointerdown={onPointerdown} />

<!-- A native disclosure, so the fields stay reachable without JavaScript. The parent is `relative`. -->
<details bind:this={root} bind:open>
  <summary
    bind:this={summary}
    class={cn(
      buttonVariants({ variant: "outline" }),
      "h-10 cursor-pointer list-none [&::-webkit-details-marker]:hidden",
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
    class="bg-popover text-popover-foreground absolute inset-x-0 top-full z-30 mt-2 grid max-h-[70dvh] gap-4 overflow-y-auto rounded-lg border p-4 shadow-lg sm:start-auto sm:w-[28rem]"
  >
    {@render children()}
  </div>
</details>
