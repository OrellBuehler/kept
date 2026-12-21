<script lang="ts">
  import PageHeader from "$lib/components/app/page-header.svelte";
  import { resolve } from "$app/paths";
  import ChevronRightIcon from "@lucide/svelte/icons/chevron-right";
  import PlusIcon from "@lucide/svelte/icons/plus";
  import ScaleIcon from "@lucide/svelte/icons/scale";
  import TriangleAlertIcon from "@lucide/svelte/icons/triangle-alert";
  import * as Dialog from "$lib/components/ui/dialog";
  import * as Empty from "$lib/components/ui/empty";
  import { Button } from "$lib/components/ui/button";
  import Amount from "$lib/components/Amount.svelte";
  import TaxOutcome from "$lib/components/tax/TaxOutcome.svelte";
  import TaxYearForm from "$lib/components/tax/TaxYearForm.svelte";
  import type { PageProps } from "./$types";

  let { data }: PageProps = $props();

  let adding = $state(false);
</script>

<svelte:head>
  <title>Taxes · Kept</title>
</svelte:head>

<div class="mx-auto grid w-full max-w-3xl grid-cols-[minmax(0,1fr)] gap-6">
  <PageHeader
    title="Taxes"
    description="What you paid and what is still open, year by year."
  >
    {#snippet actions()}
      {#if data.years.length > 0}
        <Button variant="outline" onclick={() => (adding = true)}>
          <PlusIcon /> Add year
        </Button>
      {/if}
    {/snippet}
  </PageHeader>

  {#if data.years.length === 0}
    <Empty.Root class="border border-dashed">
      <Empty.Header>
        <Empty.Media variant="icon"><ScaleIcon /></Empty.Media>
        <Empty.Title>No tax years yet</Empty.Title>
        <Empty.Description>
          A year shows up once you set the tax year on a tax payment or a tax
          bill. You can also add one yourself.
        </Empty.Description>
      </Empty.Header>
      <Empty.Content>
        <Button onclick={() => (adding = true)}>
          <PlusIcon /> Add a tax year
        </Button>
      </Empty.Content>
    </Empty.Root>
  {:else}
    <ul class="bg-card divide-y overflow-hidden rounded-lg border">
      {#each data.years as y (y.year)}
        <li>
          <a
            href={resolve("/(app)/taxes/[year]", { year: String(y.year) })}
            class="hover:bg-muted/50 focus-visible:ring-ring/50 flex items-center gap-4 p-4 outline-none focus-visible:ring-[3px] focus-visible:ring-inset"
          >
            <span class="text-lg font-semibold tabular-nums">{y.year}</span>
            <span class="grid min-w-0 flex-1 gap-0.5">
              <TaxOutcome
                balance={y.balance}
                currency={y.currency}
                hasStatement={y.balance.creditedByOffice !== 0}
                class="font-medium"
              />
              <span class="text-muted-foreground text-xs">
                You paid <Amount
                  value={y.balance.paidByMe}
                  currency={y.currency}
                  class="text-xs"
                />
                {#if y.authority}· {y.authority}{/if}
              </span>
              {#if y.discrepancies > 0 && y.balance.creditedByOffice !== 0}
                <span class="text-destructive flex items-center gap-1 text-xs">
                  <TriangleAlertIcon class="size-3.5" aria-hidden="true" />
                  {y.discrepancies}
                  {y.discrepancies === 1 ? "difference" : "differences"} to check
                </span>
              {/if}
            </span>
            <ChevronRightIcon
              class="text-muted-foreground size-4 shrink-0"
              aria-hidden="true"
            />
          </a>
        </li>
      {/each}
    </ul>
    <p class="text-muted-foreground text-sm">
      A payment counts for a year once you set the tax year on it, or on its
      bill.
    </p>
  {/if}
</div>

<Dialog.Root bind:open={adding}>
  <Dialog.Content class="max-h-[90dvh] overflow-y-auto">
    <Dialog.Header>
      <Dialog.Title>Add a tax year</Dialog.Title>
      <Dialog.Description>You can fill in the rest later.</Dialog.Description>
    </Dialog.Header>
    <TaxYearForm
      action="?/create"
      initialYear={data.defaultYear}
      currency={data.defaultCurrency}
      submitLabel="Add tax year"
    />
  </Dialog.Content>
</Dialog.Root>
