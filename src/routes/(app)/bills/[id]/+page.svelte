<script lang="ts">
  import { untrack } from "svelte";
  import { goto } from "$app/navigation";
  import { resolve } from "$app/paths";
  import { page } from "$app/state";
  import { SvelteURLSearchParams } from "svelte/reactivity";
  import RefreshCwIcon from "@lucide/svelte/icons/refresh-cw";
  import Amount from "$lib/components/Amount.svelte";
  import BillForm from "$lib/components/bills/BillForm.svelte";
  import ConfirmActionDialog from "$lib/components/ConfirmActionDialog.svelte";
  import * as Alert from "$lib/components/ui/alert";
  import * as Dialog from "$lib/components/ui/dialog";
  import {
    billToFormValues,
    mergeRereadDraft,
    type BillFormValues,
  } from "$lib/bill-display";
  import BillDetails from "./BillDetails.svelte";
  import BillDocument from "./BillDocument.svelte";
  import BillPayments from "./BillPayments.svelte";
  import BillSummary from "./BillSummary.svelte";
  import FindPayment from "./FindPayment.svelte";
  import type { PageProps } from "./$types";

  let { data }: PageProps = $props();

  const bill = $derived(data.bill);

  const hasSearch = () =>
    page.url.searchParams.has("q") || page.url.searchParams.has("page");

  let findOpen = $state(hasSearch());
  let findContent = $state<HTMLElement | null>(null);
  // Other pages link here to change something: `?edit` opens the form.
  let editOpen = $state(page.url.searchParams.has("edit"));
  let deleteOpen = $state(false);
  let reviewDraft = $state<Partial<BillFormValues> | null>(null);
  let reviewSource = $state<"qr" | "text" | "none">("none");
  let editKey = $state(0);

  const findLabel = $derived(
    bill.status === "credit_due" || bill.status === "overpaid"
      ? "Find the refund"
      : bill.status === "partially_paid"
        ? "Find another payment"
        : bill.status === "open"
          ? "Find the payment"
          : bill.allocationCount > 0
            ? "Link another payment"
            : "Link a payment",
  );

  const formValues = $derived.by((): BillFormValues => {
    const base = billToFormValues(bill);
    if (!reviewDraft) return base;
    return mergeRereadDraft(base, reviewDraft, {
      source: reviewSource,
      hasAllocations: bill.allocationCount > 0,
    });
  });

  function openEdit() {
    reviewDraft = null;
    editKey++;
    editOpen = true;
  }

  function reviewReread(
    draft: Partial<BillFormValues>,
    source: "qr" | "text" | "none",
  ) {
    reviewDraft = draft;
    reviewSource = source;
    editKey++;
    editOpen = true;
  }

  function pageHref(n: number) {
    const params = new SvelteURLSearchParams();
    if (data.candidateQuery) params.set("q", data.candidateQuery);
    if (n > 1) params.set("page", String(n));
    const qs = params.toString();
    return resolve("/(app)/bills/[id]", { id: bill.id }) + (qs ? `?${qs}` : "");
  }

  // On touch screens the keyboard would cover the list, so the search waits for a tap.
  function skipKeyboard(event: Event) {
    if (!matchMedia("(pointer: coarse)").matches) return;
    event.preventDefault();
    findContent?.focus();
  }

  async function editClosed() {
    if (!page.url.searchParams.has("edit")) return;
    await goto(resolve("/(app)/bills/[id]", { id: bill.id }), {
      replace: true,
      reset: false,
    });
  }

  $effect(() => {
    if (!editOpen) untrack(editClosed);
  });

  async function findClosed() {
    if (!hasSearch()) return;
    await goto(resolve("/(app)/bills/[id]", { id: bill.id }), {
      replace: true,
      reset: false,
    });
  }
</script>

<svelte:head>
  <title>{bill.creditorName ?? "Bill"} · Bills · Kept</title>
</svelte:head>

<div class="grid w-full max-w-3xl grid-cols-[minmax(0,1fr)] gap-6">
  <BillSummary
    {bill}
    suggestions={data.suggestions}
    {findLabel}
    onFind={() => (findOpen = true)}
    onEdit={openEdit}
    onDelete={() => (deleteOpen = true)}
    onReread={reviewReread}
  />
  <BillPayments
    allocations={data.allocations}
    dismissed={data.dismissed}
    currency={bill.currency}
  />
  <BillDetails {data} />
  <BillDocument billId={bill.id} document={data.document} />
</div>

<Dialog.Root
  bind:open={findOpen}
  onOpenChange={(open) => {
    if (!open) findClosed();
  }}
>
  <Dialog.Content
    bind:ref={findContent}
    onOpenAutoFocus={skipKeyboard}
    class="flex max-h-[90dvh] flex-col overflow-y-auto"
  >
    <Dialog.Header class="pe-6">
      <Dialog.Title>{findLabel}</Dialog.Title>
      <Dialog.Description>
        {#if (bill.status === "open" || bill.status === "partially_paid") && bill.remaining !== null}
          <Amount value={bill.remaining} currency={bill.currency} /> still to pay{bill.creditorName
            ? ` to ${bill.creditorName}`
            : ""}.
        {:else if bill.status === "credit_due"}
          Pick the refund.
        {:else if bill.status === "overpaid"}
          Pick the refund. It counts with a minus sign.
        {:else}
          Pick a payment for this bill.
        {/if}
      </Dialog.Description>
    </Dialog.Header>
    <FindPayment
      currency={bill.currency}
      candidates={data.candidates}
      query={data.candidateQuery}
      {pageHref}
      onLinked={() => {
        findOpen = false;
        findClosed();
      }}
    />
  </Dialog.Content>
</Dialog.Root>

<Dialog.Root bind:open={editOpen}>
  <Dialog.Content class="max-h-[90dvh] overflow-y-auto sm:max-w-2xl">
    <Dialog.Header>
      <Dialog.Title>Edit bill</Dialog.Title>
      <Dialog.Description>
        {#if reviewDraft}
          Read from the PDF again. Nothing is saved until you press Save.
        {:else}
          Change what this bill says.
        {/if}
      </Dialog.Description>
    </Dialog.Header>
    {#if reviewDraft}
      <Alert.Root>
        <RefreshCwIcon />
        <Alert.Description>
          Check the values. What the PDF did not contain stays as it was.
        </Alert.Description>
      </Alert.Root>
    {/if}
    {#key editKey}
      <BillForm
        action="?/update"
        values={formValues}
        saved={billToFormValues(bill)}
        accounts={data.accounts}
        submitLabel="Save"
        successMessage="Bill updated"
        lockKindAndCurrency={bill.allocationCount > 0}
        onSuccess={() => (editOpen = false)}
        onCancel={() => (editOpen = false)}
      />
    {/key}
  </Dialog.Content>
</Dialog.Root>

<ConfirmActionDialog
  bind:open={deleteOpen}
  title="Delete this bill?"
  description="The bill and its links to payments are removed. The payments stay in your accounts. An uploaded PDF is deleted with it unless another bill uses it."
  action="?/delete"
  successMessage="Bill deleted"
/>
