<script lang="ts">
  import ChevronRightIcon from "@lucide/svelte/icons/chevron-right";
  import { cn } from "$lib/utils";

  /** The arrow of every fold, first in a `<summary>` or a collapsible trigger. */
  let { class: className }: { class?: string } = $props();
</script>

<ChevronRightIcon
  class={cn(
    "text-muted-foreground size-4 shrink-0 transition-transform motion-reduce:transition-none [[data-state=open]>&]:rotate-90 [details[open]>summary>&]:rotate-90",
    className,
  )}
  aria-hidden="true"
/>
