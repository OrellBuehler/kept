<script lang="ts">
  import { onMount } from "svelte";
  import { afterNavigate } from "$app/navigation";
  import { resolve } from "$app/paths";
  import EllipsisIcon from "@lucide/svelte/icons/ellipsis";
  import * as Sidebar from "$lib/components/ui/sidebar/index.js";
  import { cn } from "$lib/utils";
  import type { NavItem } from "./nav";

  let {
    items,
    isActive,
  }: {
    items: NavItem[];
    isActive: (href: string) => boolean;
  } = $props();

  const sidebar = Sidebar.useSidebar();
  const elsewhere = $derived(!items.some((item) => isActive(item.href)));

  afterNavigate(() => sidebar.setOpenMobile(false));

  // Browsers disagree on whether a fixed bar moves above the on-screen keyboard or
  // hides behind it; taking it away while the keyboard is up works for both.
  onMount(() => {
    const viewport = window.visualViewport;
    if (!viewport) return;
    const root = document.documentElement;
    const update = () => {
      const covered = root.clientHeight - viewport.height * viewport.scale;
      root.toggleAttribute("data-keyboard", covered > 150);
    };
    viewport.addEventListener("resize", update);
    update();
    return () => {
      viewport.removeEventListener("resize", update);
      root.removeAttribute("data-keyboard");
    };
  });

  const itemClass =
    "focus-visible:ring-ring flex h-14 w-full min-w-0 flex-col items-center justify-center gap-1 text-[11px] font-medium outline-hidden focus-visible:ring-2 focus-visible:ring-inset";
  const tone = (active: boolean) =>
    active ? "text-sidebar-accent-foreground" : "text-muted-foreground";
  const pill = (active: boolean) =>
    cn(
      "relative flex h-6 w-12 items-center justify-center rounded-full",
      active && "bg-sidebar-accent",
    );
</script>

<nav
  data-bottom-bar
  aria-label="Quick navigation"
  class="bg-background/95 fixed inset-x-0 bottom-0 z-20 border-t pr-[env(safe-area-inset-right)] pb-[env(safe-area-inset-bottom)] pl-[env(safe-area-inset-left)] backdrop-blur-md md:hidden print:hidden"
>
  <ul class="grid grid-cols-5">
    {#each items as item (item.href)}
      {@const active = isActive(item.href)}
      <li>
        <a
          href={resolve(item.href)}
          class={cn(itemClass, tone(active))}
          aria-current={active ? "page" : undefined}
          aria-label={item.badge
            ? `${item.label}, ${item.badge} overdue`
            : undefined}
        >
          <span class={pill(active)}>
            <item.icon class="size-5" aria-hidden="true" />
            {#if item.badge}
              <span
                class="bg-destructive text-destructive-foreground absolute -top-1 left-7 flex h-4 min-w-4 items-center justify-center rounded-full px-1 text-[10px] leading-none tabular-nums"
                aria-hidden="true"
              >
                {item.badge > 99 ? "99+" : item.badge}
              </span>
            {/if}
          </span>
          <span class="max-w-full truncate">{item.label}</span>
        </a>
      </li>
    {/each}
    <li>
      <button
        type="button"
        class={cn(itemClass, tone(elsewhere), "cursor-pointer")}
        aria-haspopup="dialog"
        aria-expanded={sidebar.openMobile}
        aria-current={elsewhere ? "true" : undefined}
        onclick={() => sidebar.setOpenMobile(true)}
      >
        <span class={pill(elsewhere)}>
          <EllipsisIcon class="size-5" aria-hidden="true" />
        </span>
        More
      </button>
    </li>
  </ul>
</nav>
