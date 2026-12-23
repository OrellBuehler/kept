<script lang="ts">
  import { resolve } from "$app/paths";
  import { cn } from "$lib/utils";
  import * as Card from "$lib/components/ui/card";
  import Amount from "$lib/components/Amount.svelte";
  import InfoPopover from "./InfoPopover.svelte";
  import { isSpendingAccount } from "$lib/ledger-types";
  import NetWorthChart from "./NetWorthChart.svelte";
  import { minor, type ShareBasis } from "$lib/money";
  import { usePreferences } from "$lib/preferences.svelte";
  import type { Dashboard } from "$lib/server/dashboard";

  let {
    dashboard: d,
    basis,
    class: className,
  }: { dashboard: Dashboard; basis: ShareBasis; class?: string } = $props();

  const prefs = usePreferences();

  const RANGES = [
    { value: "3m", label: "3M" },
    { value: "6m", label: "6M" },
    { value: "12m", label: "12M" },
    { value: "all", label: "All" },
  ] as const;

  const CHART_COLORS = [
    "var(--color-chart-1)",
    "var(--color-chart-2)",
    "var(--color-chart-3)",
    "var(--color-chart-4)",
  ];

  const share = $derived(basis === "share");
  const series = $derived(
    share ? (d.netWorth.shareSeries ?? d.netWorth.series) : d.netWorth.series,
  );

  const notCounted = $derived.by(() => {
    const reasons = new Set(
      d.liquidity.flatMap((l) => l.excluded.map((e) => e.reason)),
    );
    const items: string[] = [];
    if (d.invested.length > 0) items.push("securities");
    if (reasons.has("pension")) items.push("pension and pillar 3a accounts");
    if (reasons.has("investment_cash"))
      items.push("cash in investment accounts");
    if (d.accounts.some((a) => !isSpendingAccount(a.type)))
      items.push("property, mortgages and loans");
    return items;
  });

  function gainPercent(gain: number, value: number) {
    const cost = value - gain;
    if (cost <= 0) return null;
    const pct = new Intl.NumberFormat(prefs.locale, {
      minimumFractionDigits: 1,
      maximumFractionDigits: 1,
      signDisplay: "exceptZero",
    }).format((gain / cost) * 100);
    return `${pct}%`;
  }
</script>

<Card.Root
  class={cn("surface-hero shadow-raised gap-4 overflow-hidden", className)}
>
  <Card.Header>
    <Card.Title class="row-span-2 flex items-center gap-1 self-center">
      <h2 class="whitespace-nowrap">Net worth</h2>
      {#if d.netWorth.totals.length > 1}
        <InfoPopover label="How are several currencies counted?">
          <p>Each currency is shown on its own and never converted.</p>
        </InfoPopover>
      {/if}
    </Card.Title>
    <Card.Action class="self-center">
      <nav
        class="bg-muted inline-flex rounded-lg p-0.5"
        aria-label="Chart range"
      >
        {#each RANGES as r (r.value)}
          <a
            href="{resolve('/(app)')}?range={r.value}"
            data-sveltekit-reset="false"
            aria-current={d.range === r.value ? "page" : undefined}
            class={cn(
              "focus-visible:ring-ring/50 inline-flex h-8 min-w-9 items-center justify-center rounded-md px-2 text-xs font-medium transition-colors outline-none focus-visible:ring-[3px] sm:min-w-10",
              d.range === r.value
                ? "bg-background text-foreground shadow-sm"
                : "text-muted-foreground hover:text-foreground",
            )}
          >
            {r.label}
          </a>
        {/each}
      </nav>
    </Card.Action>
  </Card.Header>
  <Card.Content class="space-y-6">
    {#each d.netWorth.totals as total, i (total.currency)}
      {@const value = share ? total.shareBalance : total.balance}
      {@const points = series.find(
        (s) => s.currency === total.currency,
      )?.points}
      {@const liq = d.liquidity.find((l) => l.currency === total.currency)}
      {@const now = liq
        ? share
          ? liq.now.shareBalance
          : liq.now.balance
        : null}
      {@const inv = d.invested.find((v) => v.currency === total.currency)}
      <section
        aria-label={`Net worth ${total.currency}`}
        class="space-y-3 not-first:border-t not-first:pt-5"
      >
        <p class="text-3xl font-semibold tracking-tight sm:text-4xl">
          <Amount {value} currency={total.currency} />
        </p>
        {#if (liq && now !== null && (now !== value || liq.ladder.length > 0)) || inv}
          <dl class="grid grid-cols-2 gap-3 sm:flex sm:gap-x-10">
            {#if liq && now !== null && (now !== value || liq.ladder.length > 0)}
              <div>
                <dt
                  class="text-muted-foreground flex items-center gap-1 text-xs"
                >
                  Available now
                  <InfoPopover label="About available money">
                    <p>Money you can spend right away.</p>
                    {#if liq.ladder.length > 0}
                      <p class="font-medium">More after a notice period</p>
                      <ul class="space-y-2">
                        {#each liq.ladder as step (step.months)}
                          <li class="flex items-start justify-between gap-3">
                            <span class="min-w-0">
                              from {prefs.date(step.availableFrom)}
                              <span
                                class="text-muted-foreground block text-xs break-words"
                              >
                                {step.months}
                                {step.months === 1 ? "month's" : "months'"} notice:
                                {step.accounts.map((a) => a.name).join(", ")}
                              </span>
                            </span>
                            <Amount
                              value={share ? step.shareBalance : step.balance}
                              currency={liq.currency}
                              flow
                            />
                          </li>
                        {/each}
                      </ul>
                    {/if}
                    {#if notCounted.length > 0}
                      <p class="text-muted-foreground text-xs">
                        Not counted: {notCounted.join(", ")}.
                        <a
                          href={resolve("/(app)/settings/preferences")}
                          class="text-foreground underline underline-offset-2"
                        >
                          Change in preferences
                        </a>
                      </p>
                    {/if}
                  </InfoPopover>
                </dt>
                <dd class="text-base font-medium">
                  <Amount value={now} currency={liq.currency} />
                </dd>
              </div>
            {/if}
            {#if inv}
              {@const invested = share ? inv.shareValue : inv.value}
              {@const gain = share ? inv.shareGain : inv.gain}
              {@const pct = gainPercent(gain, invested)}
              <div>
                <dt
                  class="text-muted-foreground flex items-center gap-1 text-xs"
                >
                  Invested{inv.estimated ? " (estimated)" : ""}
                  <InfoPopover label="About invested money">
                    <p>Securities at today's market value.</p>
                    <dl class="space-y-1">
                      <div class="flex justify-between gap-3">
                        <dt class="text-muted-foreground">Cost</dt>
                        <dd>
                          <Amount
                            value={minor(invested - gain)}
                            currency={inv.currency}
                          />
                        </dd>
                      </div>
                      <div class="flex justify-between gap-3">
                        <dt class="text-muted-foreground">Gain</dt>
                        <dd>
                          <Amount value={gain} currency={inv.currency} flow />
                        </dd>
                      </div>
                    </dl>
                    {#if inv.estimated}
                      <p class="text-muted-foreground text-xs">
                        Some positions are valued at cost because a price or
                        exchange rate is missing.
                      </p>
                    {/if}
                  </InfoPopover>
                </dt>
                <dd class="text-base font-medium">
                  <a
                    href={resolve("/(app)/investments")}
                    class="hover:underline"
                  >
                    <Amount value={invested} currency={inv.currency} />
                    {#if pct}
                      <span
                        class={cn(
                          "ms-1 inline-block text-xs tabular-nums",
                          gain > 0 && "text-emerald-600 dark:text-emerald-400",
                          gain < 0 && "text-destructive",
                        )}
                      >
                        {pct}
                      </span>
                    {/if}
                  </a>
                </dd>
              </div>
            {/if}
          </dl>
        {/if}
        {#if points && points.length > 1}
          <NetWorthChart
            currency={total.currency}
            {points}
            range={d.range}
            color={CHART_COLORS[i % CHART_COLORS.length]}
            class="h-32 sm:h-56 xl:h-80"
          />
        {:else}
          <p class="text-muted-foreground text-sm">
            Not enough history yet for a chart.
          </p>
        {/if}
      </section>
    {:else}
      <p class="text-muted-foreground text-sm">
        No active accounts to total up.
      </p>
    {/each}
  </Card.Content>
</Card.Root>
