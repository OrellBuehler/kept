<script lang="ts">
  import { beforeNavigate, goto } from "$app/navigation";
  import { resolve } from "$app/paths";
  import PageHeader from "$lib/components/app/page-header.svelte";
  import * as Card from "$lib/components/ui/card";
  import * as Collapsible from "$lib/components/ui/collapsible";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu";
  import * as Empty from "$lib/components/ui/empty";
  import { Button } from "$lib/components/ui/button";
  import Amount from "$lib/components/Amount.svelte";
  import ConfirmActionDialog from "$lib/components/ConfirmActionDialog.svelte";
  import { formatReturn } from "$lib/pillar-3a";
  import { usePreferences } from "$lib/preferences.svelte";
  import { cn } from "$lib/utils";
  import ChartLineIcon from "@lucide/svelte/icons/chart-line";
  import ChevronDownIcon from "@lucide/svelte/icons/chevron-down";
  import MoreHorizontalIcon from "@lucide/svelte/icons/ellipsis";
  import PlusIcon from "@lucide/svelte/icons/plus";
  import SettingsIcon from "@lucide/svelte/icons/settings";
  import TradeFormDialog from "../accounts/[id]/TradeFormDialog.svelte";
  import PriceHistorySheet from "./PriceHistorySheet.svelte";
  import SecurityFormDialog from "./SecurityFormDialog.svelte";
  import SecurityRow from "./SecurityRow.svelte";
  import type { PageData, PageProps } from "./$types";

  type Security = PageData["securities"][number];
  type Total = PageData["overview"]["totals"][number];

  const prefs = usePreferences();

  let { data }: PageProps = $props();

  let formOpen = $state(false);
  let editing = $state<Security | null>(null);
  let deleting = $state<Security | null>(null);
  let deleteOpen = $state(false);
  let notHeldOpen = $state(false);
  // Kept after the sheet closes so its content does not vanish mid-animation.
  let shownHistory = $state<PageData["priceHistory"]>(null);

  let tradeOpen = $state(false);
  let tradeAccountId = $state("");
  // True while the security dialog is the first step of adding a trade.
  let firstStep = $state(false);
  let createdId = $state<string | null>(null);
  let preferredId = $state<string | null>(null);

  $effect(() => {
    if (data.priceHistory) shownHistory = data.priceHistory;
  });

  // Open the trade dialog once the reloaded data contains the new security.
  $effect(() => {
    if (createdId && data.securities.some((s) => s.id === createdId)) {
      preferredId = createdId;
      createdId = null;
      firstStep = false;
      tradeOpen = true;
    }
  });

  const tradeAccount = $derived(
    data.tradeAccounts.find((a) => a.id === tradeAccountId) ?? null,
  );
  // The trade dialog preselects the first security it is given.
  const tradeSecurities = $derived(
    data.securities.toSorted(
      (a, b) => Number(b.id === preferredId) - Number(a.id === preferredId),
    ),
  );
  const bySecurity = $derived(
    new Map(data.securities.map((s) => [s.id, s] as const)),
  );
  const held = $derived(
    data.overview.securities.flatMap((g) => {
      const security = bySecurity.get(g.securityId);
      return security ? [{ security, holding: g }] : [];
    }),
  );
  const notHeld = $derived(
    data.securities.filter(
      (s) => !data.overview.securities.some((g) => g.securityId === s.id),
    ),
  );

  function openForm(security: Security | null, asFirstStep = false) {
    editing = security;
    firstStep = asFirstStep;
    formOpen = true;
  }

  function addTrade(accountId: string) {
    tradeAccountId = accountId;
    preferredId = null;
    if (data.securities.length === 0) openForm(null, true);
    else tradeOpen = true;
  }

  function askDelete(security: Security) {
    deleting = security;
    deleteOpen = true;
  }

  function closeSheet() {
    void goto(resolve("/(app)/investments"), { reset: false });
  }

  // The trade dialog sends people here to create a security. We are already here,
  // so open that form instead of following the link.
  beforeNavigate((navigation) => {
    const to = navigation.to?.url;
    if (
      tradeOpen &&
      to?.pathname === resolve("/(app)/investments") &&
      !to.search
    ) {
      navigation.cancel();
      tradeOpen = false;
      openForm(null, true);
    }
  });

  const gainPercent = (t: Total) =>
    t.cost > 0
      ? formatReturn(Math.round((t.gain * 10_000) / t.cost), prefs.locale)
      : null;
</script>

<svelte:head>
  <title>Investments · Kept</title>
</svelte:head>

{#snippet addTradeButton()}
  {#if data.tradeAccounts.length === 1}
    <Button onclick={() => addTrade(data.tradeAccounts[0]!.id)}>
      <PlusIcon /> Add trade
    </Button>
  {:else if data.tradeAccounts.length > 1}
    <DropdownMenu.Root>
      <DropdownMenu.Trigger>
        {#snippet child({ props })}
          <Button {...props}><PlusIcon /> Add trade</Button>
        {/snippet}
      </DropdownMenu.Trigger>
      <DropdownMenu.Content align="start" class="w-64">
        <DropdownMenu.Label>Which account?</DropdownMenu.Label>
        {#each data.tradeAccounts as a (a.id)}
          <DropdownMenu.Item onSelect={() => addTrade(a.id)}>
            <span class="min-w-0 break-words">{a.name} ({a.currency})</span>
          </DropdownMenu.Item>
        {/each}
      </DropdownMenu.Content>
    </DropdownMenu.Root>
  {/if}
{/snippet}

<div class="grid grid-cols-[minmax(0,1fr)] gap-4">
  <PageHeader title="Investments" class="mb-2">
    {#snippet actions()}
      {#if data.securities.length > 0}
        {@render addTradeButton()}
      {/if}
      <DropdownMenu.Root>
        <DropdownMenu.Trigger>
          {#snippet child({ props })}
            <Button
              {...props}
              variant="outline"
              size="icon"
              aria-label="More investment actions"
            >
              <MoreHorizontalIcon />
            </Button>
          {/snippet}
        </DropdownMenu.Trigger>
        <DropdownMenu.Content align="end" class="w-56">
          <DropdownMenu.Item onSelect={() => openForm(null)}>
            <PlusIcon /> Add security
          </DropdownMenu.Item>
          <DropdownMenu.Item>
            {#snippet child({ props })}
              <a {...props} href={resolve("/(app)/settings/market-data")}>
                <SettingsIcon /> Automatic prices
              </a>
            {/snippet}
          </DropdownMenu.Item>
        </DropdownMenu.Content>
      </DropdownMenu.Root>
    {/snippet}
  </PageHeader>

  {#if data.securities.length === 0}
    <Empty.Root class="border border-dashed">
      <Empty.Header>
        <Empty.Media variant="icon"><ChartLineIcon /></Empty.Media>
        <Empty.Title>Track your investments</Empty.Title>
        <Empty.Description>
          {#if data.tradeAccounts.length === 0}
            Add an investment account first. Then record what you buy and see
            what it is worth.
          {:else}
            Record what you bought to see what it is worth and whether you are
            up or down.
          {/if}
        </Empty.Description>
      </Empty.Header>
      <Empty.Content>
        {#if data.tradeAccounts.length === 0}
          <Button href={resolve("/(app)/accounts")}>Go to accounts</Button>
        {:else}
          {@render addTradeButton()}
        {/if}
      </Empty.Content>
    </Empty.Root>
  {:else}
    {#if data.overview.totals.length > 0}
      <div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
        {#each data.overview.totals as t (t.currency)}
          {@const percent = gainPercent(t)}
          <Card.Root class="gap-2">
            <Card.Header>
              <Card.Description>
                Value{data.overview.totals.length > 1
                  ? ` in ${t.currency}`
                  : ""}
              </Card.Description>
              <p class="text-3xl font-semibold tracking-tight">
                <Amount value={t.value} currency={t.currency} />
              </p>
            </Card.Header>
            <Card.Content class="grid gap-1 text-sm">
              <p>
                <span class="text-muted-foreground">Gain</span>
                <Amount value={t.gain} currency={t.currency} flow />
                {#if percent}
                  <span class="text-muted-foreground tabular-nums">
                    ({percent})
                  </span>
                {/if}
              </p>
              <p class="text-muted-foreground">
                Invested
                <Amount
                  value={t.cost}
                  currency={t.currency}
                  class="text-muted-foreground"
                />
              </p>
              {#if t.estimated}
                <p class="text-muted-foreground text-xs">
                  Estimate: an exchange rate is missing, so some holdings count
                  at what you paid.
                </p>
              {/if}
            </Card.Content>
          </Card.Root>
        {/each}
      </div>
    {/if}

    <Card.Root>
      <Card.Header>
        <Card.Title>Holdings</Card.Title>
      </Card.Header>
      <Card.Content class="grid grid-cols-[minmax(0,1fr)] gap-2">
        {#if held.length === 0}
          <p class="text-muted-foreground text-sm">
            {data.tradeAccounts.length === 0
              ? "Add an investment account, then record what you buy."
              : "Nothing held yet. Add a trade to record what you bought."}
          </p>
          {#if data.tradeAccounts.length === 0}
            <Button class="w-fit" href={resolve("/(app)/accounts")}>
              Go to accounts
            </Button>
          {/if}
        {:else}
          <ul class="divide-y">
            {#each held as h (h.security.id)}
              <SecurityRow
                security={h.security}
                holding={h.holding}
                onEdit={openForm}
                onDelete={askDelete}
              />
            {/each}
          </ul>
        {/if}

        {#if notHeld.length > 0}
          <Collapsible.Root bind:open={notHeldOpen}>
            <Collapsible.Trigger
              class="text-muted-foreground hover:bg-muted/50 focus-visible:ring-ring/50 -mx-2 flex min-h-10 w-[calc(100%+1rem)] items-center justify-between gap-3 rounded-md px-2 text-start text-sm outline-none focus-visible:ring-[3px]"
            >
              <span>Not held right now ({notHeld.length})</span>
              <ChevronDownIcon
                class={cn(
                  "size-4 shrink-0 transition-transform motion-reduce:transition-none",
                  notHeldOpen && "rotate-180",
                )}
                aria-hidden="true"
              />
            </Collapsible.Trigger>
            <Collapsible.Content>
              <ul class="divide-y">
                {#each notHeld as s (s.id)}
                  <SecurityRow
                    security={s}
                    onEdit={openForm}
                    onDelete={askDelete}
                  />
                {/each}
              </ul>
            </Collapsible.Content>
          </Collapsible.Root>
        {/if}
      </Card.Content>
    </Card.Root>
  {/if}
</div>

<SecurityFormDialog
  bind:open={formOpen}
  security={editing}
  canLookup={data.marketData.canLookup}
  lookupEnabled={data.marketData.enabled}
  {firstStep}
  onCreated={(id) => {
    if (firstStep) createdId = id;
  }}
/>

{#if tradeAccount}
  <TradeFormDialog
    bind:open={tradeOpen}
    action="{resolve('/(app)/accounts/[id]', {
      id: tradeAccount.id,
    })}?/addTrade"
    currency={tradeAccount.currency}
    securities={tradeSecurities}
  />
{/if}

<PriceHistorySheet
  bind:open={
    () => data.priceHistory !== null,
    (v) => {
      if (!v) closeSheet();
    }
  }
  history={shownHistory}
/>

<ConfirmActionDialog
  bind:open={deleteOpen}
  title="Delete {deleting?.name ?? 'this security'}?"
  description="The security and its price history are removed. This is not possible while it has trades."
  action="?/deleteSecurity"
  fields={{ securityId: deleting?.id ?? "" }}
  successMessage="Security deleted"
/>
