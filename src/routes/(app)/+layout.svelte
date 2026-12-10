<script lang="ts">
  import { page } from "$app/state";
  import { deserialize } from "$app/forms";
  import { refreshAll } from "$app/navigation";
  import { toast } from "svelte-sonner";
  import { resolve, asset } from "$app/paths";
  import { cn } from "$lib/utils";
  import { userPrefersMode, setMode } from "mode-watcher";
  import LayoutDashboardIcon from "@lucide/svelte/icons/layout-dashboard";
  import LandmarkIcon from "@lucide/svelte/icons/landmark";
  import ListIcon from "@lucide/svelte/icons/list";
  import UploadIcon from "@lucide/svelte/icons/upload";
  import PiggyBankIcon from "@lucide/svelte/icons/piggy-bank";
  import VaultIcon from "@lucide/svelte/icons/vault";
  import RepeatIcon from "@lucide/svelte/icons/repeat";
  import ReceiptIcon from "@lucide/svelte/icons/receipt";
  import TrendingUpIcon from "@lucide/svelte/icons/trending-up";
  import ChartLineIcon from "@lucide/svelte/icons/chart-line";
  import ScaleIcon from "@lucide/svelte/icons/scale";
  import FileTextIcon from "@lucide/svelte/icons/file-text";
  import SettingsIcon from "@lucide/svelte/icons/settings";
  import UsersIcon from "@lucide/svelte/icons/users";
  import DatabaseBackupIcon from "@lucide/svelte/icons/database-backup";
  import ChevronsUpDownIcon from "@lucide/svelte/icons/chevrons-up-down";
  import LogOutIcon from "@lucide/svelte/icons/log-out";
  import SunIcon from "@lucide/svelte/icons/sun";
  import MoonIcon from "@lucide/svelte/icons/moon";
  import CalendarRangeIcon from "@lucide/svelte/icons/calendar-range";
  import MonitorIcon from "@lucide/svelte/icons/monitor";
  import EyeIcon from "@lucide/svelte/icons/eye";
  import EyeOffIcon from "@lucide/svelte/icons/eye-off";
  import { Button } from "$lib/components/ui/button/index.js";
  import { setPreferences } from "$lib/preferences.svelte";
  import * as Sidebar from "$lib/components/ui/sidebar/index.js";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu/index.js";
  import AppNav from "$lib/components/app/app-nav.svelte";
  import type { NavItem } from "$lib/components/app/nav";
  import type { LayoutProps } from "./$types";

  let { data, children }: LayoutProps = $props();

  // svelte-ignore state_referenced_locally
  const prefs = setPreferences(data.preferences);
  $effect.pre(() => prefs.sync(data.preferences));

  let blurPending = $state(false);

  async function toggleBlur() {
    if (blurPending) return;
    const next = !prefs.blur;
    blurPending = true;
    prefs.setBlur(next);
    try {
      const body = new FormData();
      body.set("blurAmounts", String(next));
      const res = await fetch("/settings/preferences?/setBlur", {
        method: "POST",
        headers: { "x-sveltekit-action": "true" },
        body,
      });
      const result = deserialize(await res.text());
      if (result.type !== "success") throw new Error("setBlur failed");
    } catch (err) {
      console.error("Could not save blur preference", err);
      prefs.setBlur(!next);
      toast.error("Could not save your preference. Please try again.");
      blurPending = false;
      return;
    }
    blurPending = false;
    await refreshAll();
  }

  const nav: NavItem[] = $derived([
    { href: "/(app)", label: "Dashboard", icon: LayoutDashboardIcon },
    { href: "/(app)/accounts", label: "Accounts", icon: LandmarkIcon },
    { href: "/(app)/payments", label: "Payments", icon: ListIcon },
    { href: "/(app)/investments", label: "Investments", icon: ChartLineIcon },
    { href: "/(app)/pillar-3a", label: "Pillar 3a", icon: VaultIcon },
    { href: "/(app)/import", label: "Import", icon: UploadIcon },
    {
      href: "/(app)/bills",
      label: "Bills",
      icon: ReceiptIcon,
      badge: data.overdueBills,
    },
    { href: "/(app)/budgets", label: "Budgets", icon: PiggyBankIcon },
    { href: "/(app)/forecast", label: "Forecast", icon: TrendingUpIcon },
    { href: "/(app)/recurring", label: "Recurring", icon: RepeatIcon },
    { href: "/(app)/taxes", label: "Taxes", icon: ScaleIcon },
    { href: "/(app)/review", label: "Year in review", icon: CalendarRangeIcon },
    { href: "/(app)/reports", label: "Reports", icon: FileTextIcon },
    { href: "/(app)/settings/account", label: "Settings", icon: SettingsIcon },
    ...(data.user.role === "admin"
      ? [
          {
            href: "/(app)/admin/users" as const,
            label: "Users",
            icon: UsersIcon,
          },
          {
            href: "/(app)/admin/backup" as const,
            label: "Backup",
            icon: DatabaseBackupIcon,
          },
        ]
      : []),
  ]);

  function isActive(routeId: string) {
    const href = routeId.replace("/(app)", "") || "/";
    const path = page.url.pathname;
    if (href === "/") return path === "/";
    if (href === "/settings/account") return path.startsWith("/settings");
    return path === href || path.startsWith(href + "/");
  }

  const name = $derived(data.user.displayName || data.user.username);
  const initial = $derived(name.charAt(0).toUpperCase());

  const modes = [
    { value: "light", label: "Light", icon: SunIcon },
    { value: "dark", label: "Dark", icon: MoonIcon },
    { value: "system", label: "System", icon: MonitorIcon },
  ] as const;
</script>

<Sidebar.Provider>
  <Sidebar.Root collapsible="icon">
    <Sidebar.Header>
      <a
        href={resolve("/(app)")}
        class="ring-sidebar-ring flex h-11 items-center rounded-md px-2 outline-hidden transition-opacity hover:opacity-80 focus-visible:ring-2"
        aria-label="Kept, go to dashboard"
      >
        <img
          src={asset("brand/kept-symbol-small.svg")}
          alt=""
          class="size-6 shrink-0 dark:invert"
        />
        <span
          class="ms-2 text-lg font-semibold tracking-tight group-data-[collapsible=icon]:hidden"
        >
          Kept
        </span>
      </a>
    </Sidebar.Header>
    <Sidebar.Content>
      <Sidebar.Group>
        <Sidebar.GroupContent>
          <AppNav items={nav} {isActive} />
        </Sidebar.GroupContent>
      </Sidebar.Group>
    </Sidebar.Content>
    <Sidebar.Footer>
      <Sidebar.Menu>
        <Sidebar.MenuItem>
          <DropdownMenu.Root>
            <DropdownMenu.Trigger>
              {#snippet child({ props })}
                <Sidebar.MenuButton
                  {...props}
                  size="lg"
                  class="data-[state=open]:bg-sidebar-accent"
                >
                  <span
                    class="from-brand to-chart-2 text-brand-foreground shadow-card flex size-8 shrink-0 items-center justify-center rounded-lg bg-linear-to-br text-sm font-semibold"
                    aria-hidden="true"
                  >
                    {initial}
                  </span>
                  <span class="grid min-w-0 flex-1 text-start leading-tight">
                    <span class="truncate text-sm font-medium">{name}</span>
                    {#if data.user.displayName}
                      <span class="text-muted-foreground truncate text-xs">
                        {data.user.username}
                      </span>
                    {/if}
                  </span>
                  <ChevronsUpDownIcon class="ms-auto size-4" />
                </Sidebar.MenuButton>
              {/snippet}
            </DropdownMenu.Trigger>
            <DropdownMenu.Content side="top" align="start" class="min-w-56">
              <DropdownMenu.Label class="truncate">{name}</DropdownMenu.Label>
              <DropdownMenu.Separator />
              <DropdownMenu.Item>
                {#snippet child({ props })}
                  <a href={resolve("/(app)/settings/account")} {...props}>
                    <SettingsIcon />
                    Account settings
                  </a>
                {/snippet}
              </DropdownMenu.Item>
              <DropdownMenu.Separator />
              <DropdownMenu.Group>
                <DropdownMenu.GroupHeading>Theme</DropdownMenu.GroupHeading>
                <DropdownMenu.RadioGroup
                  value={userPrefersMode.current}
                  onValueChange={(v) =>
                    setMode(v as (typeof modes)[number]["value"])}
                >
                  {#each modes as m (m.value)}
                    <DropdownMenu.RadioItem value={m.value}>
                      <m.icon />
                      {m.label}
                    </DropdownMenu.RadioItem>
                  {/each}
                </DropdownMenu.RadioGroup>
              </DropdownMenu.Group>
              <DropdownMenu.Separator />
              <form method="POST" action="/logout">
                <DropdownMenu.Item>
                  {#snippet child({ props })}
                    <button
                      type="submit"
                      {...props}
                      class={cn(props.class as string, "w-full")}
                    >
                      <LogOutIcon />
                      Log out
                    </button>
                  {/snippet}
                </DropdownMenu.Item>
              </form>
            </DropdownMenu.Content>
          </DropdownMenu.Root>
        </Sidebar.MenuItem>
      </Sidebar.Menu>
    </Sidebar.Footer>
    <Sidebar.Rail />
  </Sidebar.Root>

  <Sidebar.Inset class="min-w-0">
    <header
      class="bg-background/70 sticky top-0 z-10 flex h-12 items-center gap-2 border-b px-4 backdrop-blur-md backdrop-saturate-150"
    >
      <Sidebar.Trigger />
      <span class="text-sm font-medium md:hidden">Kept</span>
      <Button
        variant="ghost"
        size="icon"
        class="ms-auto"
        onclick={toggleBlur}
        disabled={blurPending}
        aria-pressed={prefs.blur}
        aria-label={prefs.blur ? "Show amounts" : "Hide amounts"}
        title={prefs.blur ? "Show amounts" : "Hide amounts"}
      >
        {#if prefs.blur}<EyeOffIcon />{:else}<EyeIcon />{/if}
      </Button>
    </header>
    <div class="mx-auto w-full max-w-5xl min-w-0 flex-1 p-4 md:p-8">
      {#key page.url.pathname}
        <div
          class="animate-in fade-in slide-in-from-bottom-1 duration-300 ease-out motion-reduce:animate-none"
        >
          {@render children()}
        </div>
      {/key}
    </div>
  </Sidebar.Inset>
</Sidebar.Provider>
