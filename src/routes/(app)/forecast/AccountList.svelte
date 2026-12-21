<script lang="ts">
  import * as Card from "$lib/components/ui/card";
  import * as Collapsible from "$lib/components/ui/collapsible";
  import { Button } from "$lib/components/ui/button";
  import Amount from "$lib/components/Amount.svelte";
  import NetWorthChart from "$lib/components/dashboard/NetWorthChart.svelte";
  import { usePreferences } from "$lib/preferences.svelte";
  import { cn } from "$lib/utils";
  import ChevronDownIcon from "@lucide/svelte/icons/chevron-down";
  import SettingsIcon from "@lucide/svelte/icons/settings";
  import TriangleAlertIcon from "@lucide/svelte/icons/triangle-alert";
  import type { PageData } from "./$types";

  type Forecast = PageData["forecast"];
  type Account = Forecast["accounts"][number];

  const prefs = usePreferences();

  let {
    forecast,
    onSettings,
  }: {
    forecast: Forecast;
    onSettings: (accountId: string) => void;
  } = $props();

  const chartColors = [
    "var(--color-chart-1)",
    "var(--color-chart-2)",
    "var(--color-chart-3)",
    "var(--color-chart-4)",
  ];

  let open = $state<Record<string, boolean>>({});
  let quietOpen = $state(false);

  const risk = (a: Account) =>
    a.negativeDate !== null ? 0 : a.warning !== null ? 1 : 2;
  const moves = $derived(new Set(forecast.items.map((i) => i.accountId)));
  const changing = $derived(
    forecast.accounts
      .filter((a) => a.warning !== null || moves.has(a.accountId))
      .toSorted((a, b) => risk(a) - risk(b)),
  );
  const quiet = $derived(
    forecast.accounts.filter(
      (a) => a.warning === null && !moves.has(a.accountId),
    ),
  );
  const colorOf = (a: Account) =>
    chartColors[forecast.accounts.indexOf(a) % chartColors.length]!;
</script>

<Card.Root>
  <Card.Header>
    <Card.Title>Accounts</Card.Title>
  </Card.Header>
  <Card.Content class="grid grid-cols-[minmax(0,1fr)] gap-2">
    {#if changing.length > 0}
      <ul class="divide-y">
        {#each changing as a (a.accountId)}
          <li class="py-3 first:pt-0">
            <Collapsible.Root
              bind:open={
                () => open[a.accountId] ?? false, (v) => (open[a.accountId] = v)
              }
              class="grid grid-cols-[minmax(0,1fr)] gap-1"
            >
              <Collapsible.Trigger
                class="hover:bg-muted/50 focus-visible:ring-ring/50 -mx-2 flex min-h-10 items-center justify-between gap-3 rounded-md px-2 text-start outline-none focus-visible:ring-[3px]"
              >
                <span class="flex min-w-0 flex-wrap items-center gap-x-2">
                  <span class="font-medium wrap-anywhere">{a.name}</span>
                  {#if a.negativeDate !== null}
                    <span
                      class="text-destructive inline-flex items-center gap-1 text-xs font-medium"
                    >
                      <TriangleAlertIcon class="size-3.5" aria-hidden="true" />
                      Below zero
                    </span>
                  {:else if a.warning !== null}
                    <span
                      class="inline-flex items-center gap-1 text-xs font-medium text-amber-700 dark:text-amber-400"
                    >
                      <TriangleAlertIcon class="size-3.5" aria-hidden="true" />
                      Below limit
                    </span>
                  {/if}
                </span>
                <span
                  class="text-muted-foreground flex shrink-0 items-center gap-1 text-xs"
                >
                  Chart
                  <ChevronDownIcon
                    class={cn(
                      "size-4 transition-transform motion-reduce:transition-none",
                      open[a.accountId] && "rotate-180",
                    )}
                    aria-hidden="true"
                  />
                </span>
              </Collapsible.Trigger>
              <dl class="grid gap-x-4 gap-y-1 text-sm sm:grid-cols-3">
                {#if a.hasBalance}
                  <div class="flex justify-between gap-3 sm:block">
                    <dt class="text-muted-foreground">Now</dt>
                    <dd>
                      <Amount value={a.startBalance} currency={a.currency} />
                    </dd>
                  </div>
                  <div class="flex justify-between gap-3 sm:block">
                    <dt class="text-muted-foreground">
                      Lowest, {prefs.date(a.lowest.date)}
                    </dt>
                    <dd>
                      <Amount value={a.lowest.balance} currency={a.currency} />
                    </dd>
                  </div>
                  <div class="flex justify-between gap-3 sm:block">
                    <dt class="text-muted-foreground">
                      On {prefs.date(forecast.to)}
                    </dt>
                    <dd>
                      <Amount value={a.endBalance} currency={a.currency} />
                    </dd>
                  </div>
                {:else}
                  <div class="flex justify-between gap-3 sm:col-span-3">
                    <dt class="text-muted-foreground">
                      No balance yet. Expected change
                    </dt>
                    <dd>
                      <Amount value={a.endBalance} currency={a.currency} flow />
                    </dd>
                  </div>
                {/if}
              </dl>
              <Collapsible.Content>
                {#if open[a.accountId]}
                  <div class="grid gap-3 pt-3">
                    <NetWorthChart
                      currency={a.currency}
                      points={a.points.map((p) => ({
                        date: p.date,
                        amount: p.balance,
                      }))}
                      range="3m"
                      label="Balance"
                      color={colorOf(a)}
                    />
                    <Button
                      variant="outline"
                      size="sm"
                      class="w-fit"
                      onclick={() => onSettings(a.accountId)}
                    >
                      <SettingsIcon /> Warning limit and settings
                    </Button>
                  </div>
                {/if}
              </Collapsible.Content>
            </Collapsible.Root>
          </li>
        {/each}
      </ul>
    {/if}

    {#if quiet.length > 0}
      <Collapsible.Root bind:open={quietOpen}>
        <Collapsible.Trigger
          class={cn(
            "text-muted-foreground hover:bg-muted/50 focus-visible:ring-ring/50 -mx-2 flex min-h-10 w-[calc(100%+1rem)] items-center justify-between gap-3 rounded-md px-2 text-start text-sm outline-none focus-visible:ring-[3px]",
          )}
        >
          <span>
            {quiet.length}
            {changing.length > 0 ? "other " : ""}{quiet.length === 1
              ? "account has"
              : "accounts have"} nothing expected
          </span>
          <ChevronDownIcon
            class={cn(
              "size-4 shrink-0 transition-transform motion-reduce:transition-none",
              quietOpen && "rotate-180",
            )}
            aria-hidden="true"
          />
        </Collapsible.Trigger>
        <Collapsible.Content>
          <ul class="divide-y">
            {#each quiet as a (a.accountId)}
              <li class="flex items-center gap-3 py-1.5 text-sm">
                <span class="min-w-0 flex-1 font-medium wrap-anywhere">
                  {a.name}
                </span>
                {#if a.hasBalance}
                  <Amount value={a.startBalance} currency={a.currency} />
                {:else}
                  <span class="text-muted-foreground">No balance yet</span>
                {/if}
                <Button
                  variant="ghost"
                  size="icon"
                  aria-label="Forecast settings for {a.name}"
                  onclick={() => onSettings(a.accountId)}
                >
                  <SettingsIcon />
                </Button>
              </li>
            {/each}
          </ul>
        </Collapsible.Content>
      </Collapsible.Root>
    {/if}
  </Card.Content>
</Card.Root>
