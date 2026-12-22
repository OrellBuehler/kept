<script lang="ts">
  import type { Snippet } from "svelte";
  import FoldChevron from "./fold-chevron.svelte";
  import { cn } from "$lib/utils";

  /**
   * A foldable part of a page or form. It is a native `<details>`, so fields
   * inside are submitted even while it is closed.
   */
  let {
    title,
    hint,
    open = $bindable(false),
    class: className,
    children,
  }: {
    title: string;
    hint?: string;
    open?: boolean;
    class?: string;
    children: Snippet;
  } = $props();
</script>

<details bind:open class={cn("min-w-0", className)}>
  <summary
    class="focus-visible:ring-ring/50 flex min-h-10 cursor-pointer list-none items-center gap-2 rounded-md text-sm outline-none focus-visible:ring-[3px] [&::-webkit-details-marker]:hidden"
  >
    <FoldChevron />
    <span class="min-w-0">
      <span class="font-medium">{title}</span>
      {#if hint}
        <span class="text-muted-foreground block text-xs">{hint}</span>
      {/if}
    </span>
  </summary>
  <div class="pt-3">
    {@render children()}
  </div>
</details>
