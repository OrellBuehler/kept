<script lang="ts">
  import XIcon from "@lucide/svelte/icons/x";

  let {
    chips,
    clearHref,
  }: {
    chips: { label: string; href: string }[];
    clearHref: string;
  } = $props();
</script>

{#if chips.length > 0}
  <ul class="flex flex-wrap items-center gap-2" aria-label="Active filters">
    {#each chips as chip (chip.href)}
      <li class="max-w-full">
        <!-- eslint-disable svelte/no-navigation-without-resolve -->
        <a
          href={chip.href}
          class="bg-secondary text-secondary-foreground hover:bg-secondary/80 focus-visible:ring-ring/50 flex min-h-8 max-w-full items-center gap-1.5 rounded-full px-3 text-sm outline-none focus-visible:ring-[3px]"
          aria-label="Remove filter: {chip.label}"
          data-sveltekit-reset="false"
        >
          <span class="truncate">{chip.label}</span>
          <XIcon class="size-3.5 shrink-0" aria-hidden="true" />
        </a>
        <!-- eslint-enable svelte/no-navigation-without-resolve -->
      </li>
    {/each}
    {#if chips.length > 1}
      <li>
        <!-- eslint-disable svelte/no-navigation-without-resolve -->
        <a
          href={clearHref}
          class="text-muted-foreground hover:text-foreground focus-visible:ring-ring/50 flex min-h-8 items-center rounded-sm px-1 text-sm underline underline-offset-4 outline-none focus-visible:ring-[3px]"
          data-sveltekit-reset="false"
        >
          Clear all
        </a>
        <!-- eslint-enable svelte/no-navigation-without-resolve -->
      </li>
    {/if}
  </ul>
{/if}
