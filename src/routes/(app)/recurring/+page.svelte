<script lang="ts">
  import FoldChevron from "$lib/components/app/fold-chevron.svelte";
  import { resolve } from "$app/paths";
  import PageHeader from "$lib/components/app/page-header.svelte";
  import * as Card from "$lib/components/ui/card";
  import * as Collapsible from "$lib/components/ui/collapsible";
  import * as Empty from "$lib/components/ui/empty";
  import { Button } from "$lib/components/ui/button";
  import Amount from "$lib/components/Amount.svelte";
  import RepeatIcon from "@lucide/svelte/icons/repeat";
  import type { PageProps } from "./$types";
  import SeriesEditDialog from "./SeriesEditDialog.svelte";
  import SeriesRow from "./SeriesRow.svelte";
  import type { Series } from "./types";

  let { data }: PageProps = $props();

  let editOpen = $state(false);
  let editing = $state<Series | null>(null);
  let dismissedOpen = $state(false);

  const confirmed = $derived(
    data.series.filter((s) => s.status === "confirmed"),
  );
  const suggested = $derived(
    data.series.filter((s) => s.status === "suggested"),
  );
  const dismissed = $derived(
    data.series.filter((s) => s.status === "dismissed"),
  );
  const groups = $derived(
    [
      { title: "Money out", items: confirmed.filter((s) => s.amount < 0) },
      { title: "Money in", items: confirmed.filter((s) => s.amount >= 0) },
    ].filter((g) => g.items.length > 0),
  );

  function edit(series: Series) {
    editing = series;
    editOpen = true;
  }
</script>

<svelte:head>
  <title>Recurring · Kept</title>
</svelte:head>

<PageHeader
  title="Recurring"
  description="Rent, subscriptions, salary and other payments that repeat."
  class="mb-6"
/>

{#if data.series.length === 0}
  <Empty.Root class="border border-dashed">
    <Empty.Header>
      <Empty.Media variant="icon"><RepeatIcon /></Empty.Media>
      <Empty.Title>No recurring payments found</Empty.Title>
      <Empty.Description>
        Import a few months of statements. Anything you pay or receive regularly
        shows up here.
      </Empty.Description>
    </Empty.Header>
    <Empty.Content>
      <Button href={resolve("/(app)/import")}>Import statement</Button>
    </Empty.Content>
  </Empty.Root>
{:else}
  <div class="grid grid-cols-[minmax(0,1fr)] gap-4">
    {#if suggested.length > 0}
      <Card.Root class="border-primary/40">
        <Card.Header>
          <Card.Title>{suggested.length} new to check</Card.Title>
          <Card.Description>
            Confirm what really repeats. Dismissed ones are not suggested again.
          </Card.Description>
        </Card.Header>
        <Card.Content>
          <ul class="divide-y">
            {#each suggested as s (s.id)}
              <SeriesRow
                series={s}
                cancelByDays={data.cancelByDays}
                onEdit={edit}
              />
            {/each}
          </ul>
        </Card.Content>
      </Card.Root>
    {/if}

    {#if confirmed.length > 0}
      <Card.Root>
        <Card.Header>
          <div class="flex flex-wrap gap-x-10 gap-y-3">
            {#each data.totals as t (t.currency)}
              <div>
                <Card.Description>Confirmed, per month</Card.Description>
                <p class="text-3xl font-semibold tracking-tight">
                  <Amount value={t.outflowMonthly} currency={t.currency} />
                </p>
                <p class="text-muted-foreground text-sm">
                  <Amount
                    value={t.outflowAnnual}
                    currency={t.currency}
                    class="text-muted-foreground"
                  /> a year
                </p>
                {#if t.inflowAnnual > 0}
                  <p class="text-muted-foreground text-sm">
                    Income
                    <Amount
                      value={t.inflowAnnual}
                      currency={t.currency}
                      class="text-muted-foreground"
                    /> a year
                  </p>
                {/if}
              </div>
            {/each}
          </div>
        </Card.Header>
        <Card.Content class="grid gap-4">
          {#each groups as g (g.title)}
            <div>
              {#if groups.length > 1}
                <h2 class="text-muted-foreground text-sm font-medium">
                  {g.title}
                </h2>
              {/if}
              <ul class="divide-y">
                {#each g.items as s (s.id)}
                  <SeriesRow
                    series={s}
                    cancelByDays={data.cancelByDays}
                    onEdit={edit}
                  />
                {/each}
              </ul>
            </div>
          {/each}
        </Card.Content>
      </Card.Root>
    {/if}

    {#if dismissed.length > 0}
      <Collapsible.Root bind:open={dismissedOpen} class="grid gap-2">
        <Collapsible.Trigger
          class="text-muted-foreground hover:bg-muted/50 focus-visible:ring-ring/50 flex min-h-10 w-full items-center gap-2 rounded-md px-2 text-start text-sm outline-none focus-visible:ring-[3px]"
        >
          <FoldChevron />
          <span>Dismissed ({dismissed.length})</span>
        </Collapsible.Trigger>
        <Collapsible.Content>
          <Card.Root>
            <Card.Content>
              <ul class="divide-y">
                {#each dismissed as s (s.id)}
                  <SeriesRow
                    series={s}
                    cancelByDays={data.cancelByDays}
                    onEdit={edit}
                  />
                {/each}
              </ul>
            </Card.Content>
          </Card.Root>
        </Collapsible.Content>
      </Collapsible.Root>
    {/if}
  </div>
{/if}

<SeriesEditDialog
  bind:open={editOpen}
  series={editing}
  cancelByDays={data.cancelByDays}
/>
