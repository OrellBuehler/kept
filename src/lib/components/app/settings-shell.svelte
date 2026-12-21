<script lang="ts">
  import type { Snippet } from "svelte";
  import { page } from "$app/state";
  import { resolve } from "$app/paths";
  import ChevronsUpDownIcon from "@lucide/svelte/icons/chevrons-up-down";
  import CheckIcon from "@lucide/svelte/icons/check";
  import { Button } from "$lib/components/ui/button/index.js";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu/index.js";
  import { SETTINGS_GROUPS, type SettingsTab } from "./settings-nav";
  import { cn } from "$lib/utils";

  let {
    sections,
    children,
  }: {
    sections: (SettingsTab & { route: "/(app)/settings/account" })[];
    children: Snippet;
  } = $props();

  const groups = $derived(
    SETTINGS_GROUPS.filter(
      (g) => g.key !== "admin" || page.data.user?.role === "admin",
    )
      .map((g) => ({
        ...g,
        items: sections
          .filter((s) => s.group === g.key)
          .map((s) => {
            const path = s.route.replace("/(app)", "");
            return {
              ...s,
              href: resolve(s.route),
              active:
                page.url.pathname === path ||
                page.url.pathname.startsWith(`${path}/`),
            };
          }),
      }))
      .filter((g) => g.items.length > 0),
  );
  const current = $derived(
    groups.flatMap((g) => g.items).find((s) => s.active)?.label,
  );
</script>

<div class="lg:grid lg:grid-cols-[11rem_minmax(0,1fr)] lg:items-start lg:gap-8">
  <DropdownMenu.Root>
    <DropdownMenu.Trigger>
      {#snippet child({ props })}
        <Button
          {...props}
          variant="outline"
          class="mb-5 h-10 w-full max-w-2xl justify-between lg:hidden"
        >
          <span class="truncate">
            <span class="text-muted-foreground font-normal">Settings:</span>
            {current}
          </span>
          <ChevronsUpDownIcon />
        </Button>
      {/snippet}
    </DropdownMenu.Trigger>
    <DropdownMenu.Content
      align="start"
      class="w-(--bits-dropdown-menu-anchor-width) max-w-sm"
    >
      {#each groups as group (group.key)}
        <DropdownMenu.Group>
          <DropdownMenu.GroupHeading
            class="text-muted-foreground text-xs font-medium"
          >
            {group.label}
          </DropdownMenu.GroupHeading>
          {#each group.items as item (item.route)}
            <DropdownMenu.Item class="h-10">
              {#snippet child({ props })}
                <a
                  {...props}
                  href={item.href}
                  aria-current={item.active ? "page" : undefined}
                >
                  <span class={cn("flex-1", item.active && "font-medium")}>
                    {item.label}
                  </span>
                  {#if item.active}<CheckIcon />{/if}
                </a>
              {/snippet}
            </DropdownMenu.Item>
          {/each}
        </DropdownMenu.Group>
      {/each}
    </DropdownMenu.Content>
  </DropdownMenu.Root>

  <nav aria-label="Settings" class="sticky top-16 hidden gap-4 lg:grid">
    {#each groups as group (group.key)}
      <div class="grid gap-0.5">
        <p
          id="settings-group-{group.key}"
          class="text-muted-foreground px-2.5 pb-1 text-xs font-medium"
        >
          {group.label}
        </p>
        <ul
          aria-labelledby="settings-group-{group.key}"
          class="grid gap-0.5 text-sm"
        >
          {#each group.items as item (item.route)}
            <li>
              <a
                href={item.href}
                aria-current={item.active ? "page" : undefined}
                class={cn(
                  "focus-visible:ring-ring/50 block rounded-md px-2.5 py-1.5 outline-none focus-visible:ring-[3px]",
                  item.active
                    ? "bg-accent text-accent-foreground font-medium"
                    : "text-muted-foreground hover:bg-accent/60 hover:text-foreground",
                )}
              >
                {item.label}
              </a>
            </li>
          {/each}
        </ul>
      </div>
    {/each}
  </nav>

  <div class="max-w-2xl min-w-0">
    {@render children()}
  </div>
</div>
