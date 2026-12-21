<script lang="ts">
  import type { Snippet } from "svelte";
  import EllipsisIcon from "@lucide/svelte/icons/ellipsis";
  import { Button } from "$lib/components/ui/button/index.js";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu/index.js";
  import { cn } from "$lib/utils";

  let {
    title,
    description,
    actions,
    menu,
    menuLabel = "More actions",
    class: className,
  }: {
    title: string;
    description?: string | Snippet;
    /** The primary action of the page. */
    actions?: Snippet;
    /** Secondary actions, as `DropdownMenu.Item`s of a "…" menu after `actions`. */
    menu?: Snippet;
    menuLabel?: string;
    class?: string;
  } = $props();
</script>

<header
  class={cn(
    "flex flex-wrap items-end justify-between gap-x-4 gap-y-3",
    className,
  )}
>
  <div class="min-w-0">
    <h1 class="text-2xl font-semibold tracking-tight text-balance md:text-3xl">
      {title}
    </h1>
    {#if description}
      <p class="text-muted-foreground mt-1 text-sm">
        {#if typeof description === "string"}{description}{:else}{@render description()}{/if}
      </p>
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
                aria-label={menuLabel}
              >
                <EllipsisIcon />
              </Button>
            {/snippet}
          </DropdownMenu.Trigger>
          <DropdownMenu.Content align="end" class="min-w-48">
            {@render menu()}
          </DropdownMenu.Content>
        </DropdownMenu.Root>
      {/if}
    </div>
  {/if}
</header>
