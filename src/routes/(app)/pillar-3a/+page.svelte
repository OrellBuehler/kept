<script lang="ts">
  import PageHeader from "$lib/components/app/page-header.svelte";
  import { resolve } from "$app/paths";
  import * as Empty from "$lib/components/ui/empty";
  import { Button } from "$lib/components/ui/button";
  import PiggyBankIcon from "@lucide/svelte/icons/piggy-bank";
  import ContributionsCard from "./ContributionsCard.svelte";
  import OrphanAnnotationsCard from "./OrphanAnnotationsCard.svelte";
  import PastYearsCard from "./PastYearsCard.svelte";
  import PerformanceCard from "./PerformanceCard.svelte";
  import ThisYearCard from "./ThisYearCard.svelte";
  import ValueCard from "./ValueCard.svelte";
  import type { PageProps } from "./$types";

  let { data }: PageProps = $props();

  const overview = $derived(data.overview);
  const thisYear = $derived(Number(data.today.slice(0, 4)));
  const current = $derived(overview.years.find((y) => y.year === thisYear));
  const past = $derived(overview.years.filter((y) => y.year < thisYear));
</script>

<svelte:head>
  <title>Pillar 3a · Kept</title>
</svelte:head>

<div class="grid grid-cols-[minmax(0,1fr)] gap-4">
  <PageHeader
    title="Pillar 3a"
    description="Your tax-deductible retirement savings."
    class="mb-2"
  />

  {#if data.accounts.length === 0}
    <Empty.Root class="border border-dashed">
      <Empty.Header>
        <Empty.Media variant="icon"><PiggyBankIcon /></Empty.Media>
        <Empty.Title>No Pillar 3a account yet</Empty.Title>
        <Empty.Description>
          Add an account of type Pillar 3a to see how much you can still pay in
          this year and what it is worth.
        </Empty.Description>
      </Empty.Header>
      <Empty.Content>
        <Button href={resolve("/(app)/accounts")}>Go to accounts</Button>
      </Empty.Content>
    </Empty.Root>
  {:else}
    {#if current}
      <ThisYearCard
        row={current}
        today={data.today}
        buyIn={past.filter((y) => y.buyInEligible)}
      />
    {/if}

    <OrphanAnnotationsCard orphans={overview.orphanAnnotations} />

    <ValueCard {overview} accounts={data.accounts} />

    {#if overview.portfolios.length > 0}
      <ContributionsCard
        contributions={data.contributions}
        portfolios={overview.portfolios}
        gaps={overview.gaps}
      />

      <PerformanceCard
        performance={data.performance}
        portfolios={overview.portfolios}
      />
    {/if}

    {#if past.length > 0}
      <PastYearsCard years={past} />
    {/if}
  {/if}
</div>
