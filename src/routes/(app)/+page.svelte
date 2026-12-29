<script lang="ts">
  import PageHeader from "$lib/components/app/page-header.svelte";
  import AccountsCard from "$lib/components/dashboard/AccountsCard.svelte";
  import Attention from "$lib/components/dashboard/Attention.svelte";
  import BasisToggle from "$lib/components/dashboard/BasisToggle.svelte";
  import BillsCard from "$lib/components/dashboard/BillsCard.svelte";
  import GettingStarted from "$lib/components/dashboard/GettingStarted.svelte";
  import MonthCard from "$lib/components/dashboard/MonthCard.svelte";
  import NetWorthCard from "$lib/components/dashboard/NetWorthCard.svelte";
  import type { ShareBasis } from "$lib/money";
  import { cn } from "$lib/utils";
  import type { PageProps } from "./$types";

  let { data }: PageProps = $props();
  const d = $derived(data.dashboard);

  let basis = $state<ShareBasis>("share");

  const started = $derived(
    d.accounts.some((a) => !a.noData || a.balance !== 0),
  );
  const shown = $derived<ShareBasis>(d.hasShared ? basis : "total");
  const hasBillsCard = $derived(
    d.bills.upcoming.length > 0 || d.bills.awaitingRefund.count > 0,
  );
</script>

<svelte:head>
  <title>Dashboard · Kept</title>
</svelte:head>

<PageHeader title="Dashboard" class="mb-4">
  {#snippet actions()}
    {#if started && d.hasShared}
      <BasisToggle bind:basis />
    {/if}
  {/snippet}
</PageHeader>

<div
  class={cn("grid grid-cols-1 gap-4", started ? "xl:grid-cols-3" : "max-w-2xl")}
>
  <Attention
    dashboard={d}
    forecastAlerts={data.forecastAlerts}
    needsAmount={data.needsAmount}
    cancelDeadlines={data.cancelDeadlines}
    includeEmptyAccounts={started}
    class={started ? "xl:col-span-3" : undefined}
  />
  {#if started}
    <NetWorthCard dashboard={d} basis={shown} class="xl:col-span-2" />
    <MonthCard dashboard={d} basis={shown} />
    {#if hasBillsCard}
      <BillsCard bills={d.bills} class="xl:self-start" />
    {/if}
    <AccountsCard
      accounts={d.accounts}
      basis={shown}
      class={hasBillsCard ? "xl:col-span-2" : "xl:col-span-3"}
    />
  {:else}
    <GettingStarted dashboard={d} />
    {#if hasBillsCard}
      <BillsCard bills={d.bills} />
    {/if}
  {/if}
</div>
