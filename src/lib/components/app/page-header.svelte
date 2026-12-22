<script lang="ts">
  import type { Snippet } from "svelte";
  import ArrowLeftIcon from "@lucide/svelte/icons/arrow-left";
  import EllipsisIcon from "@lucide/svelte/icons/ellipsis";
  import { Button } from "$lib/components/ui/button/index.js";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu/index.js";
  import { cn } from "$lib/utils";

  let {
    title,
    subtitle,
    description,
    back,
    actions,
    menu,
    menuLabel = "More actions",
    menuDisabled = false,
    class: className,
  }: {
    title: string;
    /** Short details that identify the titled thing; they stay with the title when `actions` wrap. */
    subtitle?: Snippet;
    description?: string | Snippet;
    /** The page this one belongs to, named by its title. */
    back?: { href: string; label: string };
    /** The primary action of the page. */
    actions?: Snippet;
    /** Secondary actions, as `DropdownMenu.Item`s of a "…" menu after `actions`. */
    menu?: Snippet;
    menuLabel?: string;
    menuDisabled?: boolean;
    class?: string;
  } = $props();
</script>

<header class={cn("grid grid-cols-[minmax(0,1fr)] gap-0.5", className)}>
  {#if back}
    <!-- eslint-disable svelte/no-navigation-without-resolve -->
    <a
      href={back.href}
      class="text-muted-foreground hover:text-foreground focus-visible:ring-ring/50 -mt-2 flex w-fit max-w-full items-center gap-1 rounded-md py-2 text-sm outline-none focus-visible:ring-[3px]"
    >
      <!-- eslint-enable svelte/no-navigation-without-resolve -->
      <ArrowLeftIcon class="size-4 shrink-0" aria-hidden="true" />
      <span class="truncate">{back.label}</span>
    </a>
  {/if}
  <div class="flex flex-wrap items-start justify-between gap-x-4 gap-y-3">
    <div
      class="grid max-w-full min-w-0 flex-auto grid-cols-[minmax(0,1fr)] gap-0.5"
    >
      <h1
        class="text-2xl leading-9 font-semibold tracking-tight text-balance break-words md:text-3xl md:leading-9"
      >
        {title}
      </h1>
      {#if subtitle}
        <div class="text-muted-foreground text-sm">{@render subtitle()}</div>
      {/if}
    </div>
    {#if actions || menu}
      <div class="flex flex-wrap items-center gap-2">
        {@render actions?.()}
        {#if menu}
          <DropdownMenu.Root>
            <DropdownMenu.Trigger>
              {#snippet child({ props })}
                <Button
                  {...props}
                  variant="outline"
                  size="icon"
                  class="max-sm:size-10"
                  aria-label={menuLabel}
                  disabled={menuDisabled}
                >
                  <EllipsisIcon />
                </Button>
              {/snippet}
            </DropdownMenu.Trigger>
            <DropdownMenu.Content align="end" class="w-56">
              {@render menu()}
            </DropdownMenu.Content>
          </DropdownMenu.Root>
        {/if}
      </div>
    {/if}
  </div>
  {#if description}
    <p class="text-muted-foreground text-sm">
      {#if typeof description === "string"}{description}{:else}{@render description()}{/if}
    </p>
  {/if}
</header>
