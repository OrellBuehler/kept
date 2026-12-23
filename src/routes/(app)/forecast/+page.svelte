<script lang="ts">
  import { resolve } from "$app/paths";
  import { cn } from "$lib/utils";
  import * as Empty from "$lib/components/ui/empty";
  import { Button } from "$lib/components/ui/button";
  import PageHeader from "$lib/components/app/page-header.svelte";
  import { usePreferences } from "$lib/preferences.svelte";
  import ConfirmActionDialog from "$lib/components/ConfirmActionDialog.svelte";
  import PlusIcon from "@lucide/svelte/icons/plus";
  import TrendingUpIcon from "@lucide/svelte/icons/trending-up";
  import type { PageData, PageProps } from "./$types";
  import AccountList from "./AccountList.svelte";
  import AccountSettingsDialog from "./AccountSettingsDialog.svelte";
  import ComingUp from "./ComingUp.svelte";
  import ForecastAnswer from "./ForecastAnswer.svelte";
  import PlannedItemDialog from "./PlannedItemDialog.svelte";

  type Planned = PageData["planned"][number];

  const prefs = usePreferences();

  let { data }: PageProps = $props();
  const f = $derived(data.forecast);

  const accountNames = $derived(
    new Map(f.accounts.map((a) => [a.accountId, a.name])),
  );
  const accountOptions = $derived(
    f.accounts.map((a) => ({
      id: a.accountId,
      name: a.name,
      currency: a.currency,
    })),
  );
  const currencies = $derived(
    [...new Set(f.accounts.map((a) => a.currency))].sort(),
  );
  const defaultAccountId = $derived(
    data.settings.find((s) => s.defaultPayment)?.accountId ??
      accountOptions[0]?.id ??
      "",
  );

  let plannedOpen = $state(false);
  let editing = $state<Planned | null>(null);
  let deleteOpen = $state(false);
  let deleting = $state<Planned | null>(null);
  let settingsOpen = $state(false);
  let settingsAccountId = $state<string | null>(null);
  let choosingPayer = $state(false);

  const settingsAccount = $derived(
    accountOptions.find((a) => a.id === settingsAccountId) ?? null,
  );
  const settingsFor = $derived(
    data.settings.find((s) => s.accountId === settingsAccountId),
  );

  function openPlanned(item: Planned | null) {
    editing = item;
    plannedOpen = true;
  }

  function openSettings(accountId: string, asPayer = false) {
    settingsAccountId = accountId;
    choosingPayer = asPayer;
    settingsOpen = true;
  }

  function askDelete(item: Planned) {
    deleting = item;
    deleteOpen = true;
  }
</script>

<svelte:head>
  <title>Forecast · Kept</title>
</svelte:head>

<PageHeader
  title="Forecast"
  description={`Expected balances until ${prefs.date(f.to)}.`}
  class="mb-6"
>
  {#snippet actions()}
    {#if f.accounts.length > 0}
      <nav
        class="bg-muted inline-flex rounded-lg p-0.5"
        aria-label="Forecast period"
      >
        {#each data.horizons as h (h)}
          <a
            href="{resolve('/(app)/forecast')}?days={h}"
            data-sveltekit-reset="false"
            aria-current={data.days === h ? "page" : undefined}
            class={cn(
              "focus-visible:ring-ring/50 rounded-md px-3 py-2 text-xs font-medium transition-colors outline-none focus-visible:ring-[3px] sm:py-1.5",
              data.days === h
                ? "bg-background text-foreground shadow-sm"
                : "text-muted-foreground hover:text-foreground",
            )}
          >
            {h} days
          </a>
        {/each}
      </nav>
      <Button onclick={() => openPlanned(null)}>
        <PlusIcon /> Add planned payment
      </Button>
    {/if}
  {/snippet}
</PageHeader>

{#if f.accounts.length === 0}
  <Empty.Root class="border border-dashed">
    <Empty.Header>
      <Empty.Media variant="icon"><TrendingUpIcon /></Empty.Media>
      <Empty.Title>No accounts to forecast</Empty.Title>
      <Empty.Description>
        The forecast shows whether your money lasts until your next bills are
        paid. Add an account first.
      </Empty.Description>
    </Empty.Header>
    <Empty.Content>
      <Button href={resolve("/(app)/accounts")}>Go to accounts</Button>
    </Empty.Content>
  </Empty.Root>
{:else}
  <div class="grid grid-cols-[minmax(0,1fr)] gap-4">
    <ForecastAnswer
      forecast={f}
      days={data.days}
      suggested={data.suggestedRecurring}
      onChoosePayer={(id) => openSettings(id, true)}
    />
    <AccountList forecast={f} onSettings={openSettings} />
    <ComingUp
      items={f.items}
      planned={data.planned}
      {accountNames}
      days={data.days}
      to={f.to}
      onEdit={openPlanned}
      onDelete={askDelete}
    />
  </div>
{/if}

<PlannedItemDialog
  bind:open={plannedOpen}
  item={editing}
  today={data.today}
  accounts={accountOptions}
  {currencies}
  {defaultAccountId}
/>

<AccountSettingsDialog
  bind:open={settingsOpen}
  account={settingsAccount}
  threshold={settingsFor?.threshold ?? null}
  defaultPayment={choosingPayer || (settingsFor?.defaultPayment ?? false)}
/>

<ConfirmActionDialog
  bind:open={deleteOpen}
  title="Delete {deleting?.label ?? 'this planned payment'}?"
  description="Your accounts and bills are not affected."
  action="?/deletePlanned"
  fields={{ id: deleting?.id ?? "" }}
  successMessage="Planned payment deleted"
/>
