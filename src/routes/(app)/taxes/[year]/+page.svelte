<script lang="ts">
  import PageHeader from "$lib/components/app/page-header.svelte";
  import { enhance } from "$app/forms";
  import { resolve } from "$app/paths";
  import ArrowLeftIcon from "@lucide/svelte/icons/arrow-left";
  import DownloadIcon from "@lucide/svelte/icons/download";
  import EllipsisIcon from "@lucide/svelte/icons/ellipsis";
  import PencilIcon from "@lucide/svelte/icons/pencil";
  import TriangleAlertIcon from "@lucide/svelte/icons/triangle-alert";
  import Trash2Icon from "@lucide/svelte/icons/trash-2";
  import ConfirmActionDialog from "$lib/components/ConfirmActionDialog.svelte";
  import DeductionsPanel from "$lib/components/tax/DeductionsPanel.svelte";
  import StatementLineDialog from "$lib/components/tax/StatementLineDialog.svelte";
  import TaxPayments from "$lib/components/tax/TaxPayments.svelte";
  import TaxSummary from "$lib/components/tax/TaxSummary.svelte";
  import TaxYearForm from "$lib/components/tax/TaxYearForm.svelte";
  import * as Alert from "$lib/components/ui/alert";
  import * as Dialog from "$lib/components/ui/dialog";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu";
  import * as Tabs from "$lib/components/ui/tabs";
  import { Button } from "$lib/components/ui/button";
  import type { PageProps } from "./$types";

  let { data }: PageProps = $props();

  const rec = $derived(data.reconciliation);
  const year = $derived(rec.year);
  const reportHref = $derived(
    `${resolve("/(app)/reports/[kind]", { kind: "tax" })}?year=${encodeURIComponent(String(year.year))}`,
  );

  let tab = $state("payments");
  let lineOpen = $state(false);
  let editOpen = $state(false);
  let deleteOpen = $state(false);
</script>

<svelte:head>
  <title>Tax {year.year} · Kept</title>
</svelte:head>

<div class="mx-auto grid w-full max-w-3xl grid-cols-[minmax(0,1fr)] gap-6">
  <div class="grid gap-3">
    <a
      href={resolve("/(app)/taxes")}
      class="text-muted-foreground hover:text-foreground -my-2 inline-flex w-fit items-center gap-1 py-2 text-sm"
    >
      <ArrowLeftIcon class="size-4" /> Taxes
    </a>
    <PageHeader
      title="Tax {year.year}"
      description={year.authority ?? undefined}
    >
      {#snippet actions()}
        <Button
          variant="outline"
          href={reportHref}
          data-sveltekit-reload
          download
        >
          <DownloadIcon /> PDF report
        </Button>
        <DropdownMenu.Root>
          <DropdownMenu.Trigger>
            {#snippet child({ props })}
              <Button
                {...props}
                variant="outline"
                size="icon"
                aria-label="More actions"
              >
                <EllipsisIcon />
              </Button>
            {/snippet}
          </DropdownMenu.Trigger>
          <DropdownMenu.Content align="end" class="w-56">
            <DropdownMenu.Item onSelect={() => (editOpen = true)}>
              <PencilIcon /> Edit year details
            </DropdownMenu.Item>
            {#if year.id !== null}
              <DropdownMenu.Item
                variant="destructive"
                onSelect={() => (deleteOpen = true)}
              >
                <Trash2Icon /> Delete year details
              </DropdownMenu.Item>
            {/if}
          </DropdownMenu.Content>
        </DropdownMenu.Root>
      {/snippet}
    </PageHeader>
  </div>

  {#if data.deductionMoves > 0}
    <Alert.Root>
      <TriangleAlertIcon />
      <Alert.Title>Moved during the last update</Alert.Title>
      <Alert.Description>
        <p>
          {data.deductionMoves}
          {data.deductionMoves === 1
            ? "payment now counts"
            : "payments now count"}
          as a deduction instead of a tax payment.
        </p>
        <div class="mt-2 flex flex-wrap gap-2">
          <Button
            type="button"
            size="sm"
            variant="outline"
            onclick={() => (tab = "deductions")}
          >
            Review
          </Button>
          <form method="POST" action="?/undoDeductionMoves" use:enhance>
            <Button type="submit" size="sm" variant="outline">Undo</Button>
          </form>
          <form method="POST" action="?/dismissDeductionMoves" use:enhance>
            <Button type="submit" size="sm" variant="ghost">Dismiss</Button>
          </form>
        </div>
      </Alert.Description>
    </Alert.Root>
  {/if}

  <TaxSummary reconciliation={rec} onEnterTotal={() => (editOpen = true)} />

  {#if year.notes}
    <p class="text-muted-foreground text-sm break-words whitespace-pre-line">
      {year.notes}
    </p>
  {/if}

  <Tabs.Root bind:value={tab}>
    <Tabs.List>
      <Tabs.Trigger value="payments" class="px-3">Payments</Tabs.Trigger>
      <Tabs.Trigger value="deductions" class="px-3">Deductions</Tabs.Trigger>
    </Tabs.List>
    <Tabs.Content
      value="payments"
      class="grid grid-cols-[minmax(0,1fr)] gap-6 pt-2"
    >
      <TaxPayments reconciliation={rec} onAddLine={() => (lineOpen = true)} />
    </Tabs.Content>
    <Tabs.Content
      value="deductions"
      class="grid grid-cols-[minmax(0,1fr)] gap-6 pt-2"
    >
      <DeductionsPanel
        summary={data.deductions}
        mappings={data.deductionMappings}
        pillar3a={data.pillar3a}
      />
    </Tabs.Content>
  </Tabs.Root>
</div>

<StatementLineDialog bind:open={lineOpen} />

<Dialog.Root bind:open={editOpen}>
  <Dialog.Content class="max-h-[90dvh] overflow-y-auto">
    <Dialog.Header>
      <Dialog.Title>Details of {year.year}</Dialog.Title>
      <Dialog.Description>
        The tax office and what you owe for the year.
      </Dialog.Description>
    </Dialog.Header>
    <TaxYearForm
      action="?/saveDetails"
      year={year.year}
      authority={year.authority}
      currency={year.currency}
      assessedTotal={year.assessedTotal}
      notes={year.notes}
      submitLabel="Save"
      successMessage="Details saved"
      onSuccess={() => (editOpen = false)}
    />
  </Dialog.Content>
</Dialog.Root>

<ConfirmActionDialog
  bind:open={deleteOpen}
  title="Delete the details of tax year {year.year}?"
  description="The tax office, the final tax amount and the statement lines are removed. Payments and bills keep their tax year."
  action="?/deleteYear"
  successMessage="Tax year deleted"
/>
