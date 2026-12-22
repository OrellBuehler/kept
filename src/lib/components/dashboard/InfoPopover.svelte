<script lang="ts">
  import type { Snippet } from "svelte";
  import * as Popover from "$lib/components/ui/popover";
  import InfoIcon from "@lucide/svelte/icons/info";

  let { label, children }: { label: string; children: Snippet } = $props();
</script>

<Popover.Root>
  <Popover.Trigger
    class="text-muted-foreground hover:text-foreground focus-visible:ring-ring/50 -my-2.5 inline-flex size-9 shrink-0 items-center justify-center rounded-full outline-none focus-visible:ring-[3px]"
    aria-label={label}
  >
    <InfoIcon class="size-4" aria-hidden="true" />
  </Popover.Trigger>
  <Popover.Content
    class="w-72 max-w-[calc(100vw-2rem)] space-y-2 text-sm font-normal"
    collisionPadding={16}
  >
    {@render children()}
  </Popover.Content>
</Popover.Root>
