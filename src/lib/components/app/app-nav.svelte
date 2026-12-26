<script lang="ts">
  import { resolve } from "$app/paths";
  import ChevronRightIcon from "@lucide/svelte/icons/chevron-right";
  import type { NavGroup, NavItem } from "./nav";
  import type { NavGroups } from "./nav-groups.svelte";
  import * as Collapsible from "$lib/components/ui/collapsible/index.js";
  import * as Sidebar from "$lib/components/ui/sidebar/index.js";
  import { cn } from "$lib/utils";

  let {
    items,
    groups = [],
    navGroups,
    isActive,
  }: {
    items: NavItem[];
    groups?: NavGroup[];
    navGroups?: NavGroups;
    isActive: (href: string) => boolean;
  } = $props();

  const sidebar = Sidebar.useSidebar();

  const holdsPage = (group: NavGroup) =>
    group.items.some((item) => isActive(item.href));

  const isOpen = (group: NavGroup) =>
    holdsPage(group) || !!navGroups?.open.includes(group.key);
</script>

{#snippet menu(list: NavItem[])}
  <Sidebar.Menu>
    {#each list as item (item.href)}
      <Sidebar.MenuItem>
        <Sidebar.MenuButton
          isActive={isActive(item.href)}
          tooltipContent={item.label}
          class="text-sidebar-foreground/80 data-[active=true]:[&>svg]:text-sidebar-primary h-9 transition-colors max-md:h-10"
        >
          {#snippet child({ props })}
            <a
              href={resolve(item.href)}
              {...props}
              aria-current={isActive(item.href) ? "page" : undefined}
              aria-label={item.badge
                ? `${item.label}, ${item.badge} overdue`
                : undefined}
              onclick={() => sidebar.setOpenMobile(false)}
            >
              <item.icon />
              <span>{item.label}</span>
            </a>
          {/snippet}
        </Sidebar.MenuButton>
        {#if item.badge}
          <Sidebar.MenuBadge
            class="bg-destructive !top-2 text-white peer-hover/menu-button:text-white peer-data-[active=true]/menu-button:text-white max-md:!top-2.5"
            aria-hidden="true"
          >
            {item.badge > 99 ? "99+" : item.badge}
          </Sidebar.MenuBadge>
        {/if}
      </Sidebar.MenuItem>
    {/each}
  </Sidebar.Menu>
{/snippet}

{@render menu(items)}

{#if groups.length > 0}
  <div class="mt-3 flex flex-col gap-1 group-data-[collapsible=icon]:mt-1">
    {#each groups as group (group.key)}
      {@const locked = holdsPage(group)}
      <Sidebar.Separator
        class="mx-0 hidden group-data-[collapsible=icon]:block"
      />
      <Collapsible.Root
        bind:open={
          () => isOpen(group),
          (open) => {
            if (!locked) navGroups?.set(group.key, open);
          }
        }
      >
        <Collapsible.Trigger>
          {#snippet child({ props })}
            <button
              {...props}
              aria-disabled={locked || undefined}
              class={cn(
                "text-muted-foreground dark:text-sidebar-foreground/70 ring-sidebar-ring flex h-8 w-full items-center gap-2 rounded-md px-2 text-xs font-medium outline-hidden group-data-[collapsible=icon]:hidden focus-visible:ring-2 max-md:h-10",
                !locked &&
                  "hover:bg-sidebar-accent hover:text-sidebar-accent-foreground dark:hover:text-sidebar-accent-foreground",
              )}
            >
              <span class="flex-1 text-start">{group.label}</span>
              {#if !locked}
                <ChevronRightIcon
                  class="size-4 transition-transform motion-reduce:transition-none [[aria-expanded=true]>&]:rotate-90"
                  aria-hidden="true"
                />
              {/if}
            </button>
          {/snippet}
        </Collapsible.Trigger>
        <Collapsible.Content forceMount>
          {#snippet child({ props, open })}
            <div
              {...props}
              class={cn(
                "group-data-[collapsible=icon]:block",
                open ? "block" : "hidden",
              )}
            >
              {@render menu(group.items)}
            </div>
          {/snippet}
        </Collapsible.Content>
      </Collapsible.Root>
    {/each}
  </div>
{/if}
