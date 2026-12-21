<script lang="ts">
  import * as ToggleGroup from "$lib/components/ui/toggle-group";
  import InfoPopover from "./InfoPopover.svelte";
  import type { ShareBasis } from "$lib/money";

  let { basis = $bindable() }: { basis: ShareBasis } = $props();

  const OPTIONS = [
    { value: "share", label: "My share" },
    { value: "total", label: "Total" },
  ] as const;
</script>

<div class="flex items-center gap-1">
  <ToggleGroup.Root
    type="single"
    aria-label="Shared accounts"
    class="bg-muted rounded-lg p-0.5"
    bind:value={
      () => basis,
      (v) => {
        if (v) basis = v as ShareBasis;
      }
    }
  >
    {#each OPTIONS as option (option.value)}
      <ToggleGroup.Item
        value={option.value}
        class="text-muted-foreground data-[state=on]:bg-background data-[state=on]:text-foreground hover:text-foreground h-9 rounded-md px-3 data-[spacing=0]:rounded-md data-[spacing=0]:first:rounded-md data-[spacing=0]:last:rounded-md data-[state=on]:shadow-sm"
      >
        {option.label}
      </ToggleGroup.Item>
    {/each}
  </ToggleGroup.Root>
  <InfoPopover label="What does my share mean?">
    <p>
      <strong class="font-medium">My share</strong> counts shared accounts only
      at your percentage.
      <strong class="font-medium">Total</strong> counts them in full.
    </p>
  </InfoPopover>
</div>
