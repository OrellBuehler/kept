<script lang="ts">
  import { resolve } from "$app/paths";
  import * as Card from "$lib/components/ui/card";
  import * as Empty from "$lib/components/ui/empty";
  import { Button } from "$lib/components/ui/button";
  import PageHeader from "$lib/components/app/page-header.svelte";
  import MonthBars from "$lib/components/review/MonthBars.svelte";
  import SankeyChart from "$lib/components/review/SankeyChart.svelte";
  import YearDetails from "$lib/components/review/YearDetails.svelte";
  import YearSummary from "$lib/components/review/YearSummary.svelte";
  import { nodeQuery } from "$lib/payment-links";
  import { usePreferences } from "$lib/preferences.svelte";
  import type { SankeyNode } from "$lib/sankey";
  import { cn } from "$lib/utils";
  import CalendarRangeIcon from "@lucide/svelte/icons/calendar-range";
  import ChevronLeftIcon from "@lucide/svelte/icons/chevron-left";
  import ChevronRightIcon from "@lucide/svelte/icons/chevron-right";
  import type { PageProps } from "./$types";

  let { data }: PageProps = $props();
  const review = $derived(data.review);

  const prefs = usePreferences();
  const several = $derived(review.currencies.length > 1);

  function nodeHref(node: SankeyNode, currency: string): string | null {
    const query = nodeQuery(node, currency, review);
    return query === null ? null : resolve("/(app)/payments") + query;
  }
</script>

<svelte:head>
  <title>Year in review {data.year} · Kept</title>
</svelte:head>

<PageHeader
  title="Year in review"
  description={review.partial
    ? `${data.year} so far, up to ${prefs.date(review.to)}.`
    : `January to December ${data.year}.`}
  class="mb-6"
>
  {#snippet actions()}
    <nav class="flex items-center gap-1" aria-label="Year">
      <Button
        variant="outline"
        size="icon"
        aria-label="Previous year"
        disabled={data.year <= data.firstYear}
        href="{resolve('/(app)/review')}?year={data.year - 1}"
      >
        <ChevronLeftIcon />
      </Button>
      <span class="min-w-16 text-center text-sm font-medium">{data.year}</span>
      <Button
        variant="outline"
        size="icon"
        aria-label="Next year"
        disabled={data.year >= data.currentYear}
        href="{resolve('/(app)/review')}?year={data.year + 1}"
      >
        <ChevronRightIcon />
      </Button>
    </nav>
  {/snippet}
</PageHeader>

{#if review.currencies.length === 0}
  <Empty.Root class="border border-dashed">
    <Empty.Header>
      <Empty.Media variant="icon"><CalendarRangeIcon /></Empty.Media>
      <Empty.Title>No payments in {data.year}</Empty.Title>
      <Empty.Description>
        Import statements for this year to see where your money went.
      </Empty.Description>
    </Empty.Header>
    <Empty.Content>
      <Button href={resolve("/(app)/import")}>Import statement</Button>
    </Empty.Content>
  </Empty.Root>
{:else}
  <div class="grid grid-cols-1 gap-10">
    {#each review.currencies as c (c.currency)}
      <section
        class="grid grid-cols-1 gap-4"
        aria-labelledby="review-{c.currency}"
      >
        <h2
          id="review-{c.currency}"
          class={cn("text-xl font-semibold", !several && "sr-only")}
        >
          {c.currency}
        </h2>
        <YearSummary
          review={c}
          year={data.year}
          partial={review.partial}
          excludedTransfers={review.excludedTransfers}
        />
        <Card.Root class="gap-4">
          <Card.Header>
            <Card.Title><h3>Where the money went</h3></Card.Title>
          </Card.Header>
          <Card.Content>
            <SankeyChart
              graph={c.sankey}
              currency={c.currency}
              nodeHref={(node) => nodeHref(node, c.currency)}
            />
          </Card.Content>
        </Card.Root>
        <div class="grid grid-cols-1 items-start gap-4 xl:grid-cols-2">
          <MonthBars review={c} />
          <YearDetails review={c} year={data.year} period={review} />
        </div>
      </section>
    {/each}
  </div>
{/if}
