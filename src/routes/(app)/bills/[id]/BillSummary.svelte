<script lang="ts">
  import { enhance } from "$app/forms";
  import { resolve } from "$app/paths";
  import type { SubmitFunction } from "$app/forms";
  import { toast } from "svelte-sonner";
  import BanIcon from "@lucide/svelte/icons/ban";
  import CircleAlertIcon from "@lucide/svelte/icons/circle-alert";
  import CircleCheckIcon from "@lucide/svelte/icons/circle-check";
  import ClockIcon from "@lucide/svelte/icons/clock";
  import HeartPulseIcon from "@lucide/svelte/icons/heart-pulse";
  import HistoryIcon from "@lucide/svelte/icons/history";
  import LinkIcon from "@lucide/svelte/icons/link";
  import PencilIcon from "@lucide/svelte/icons/pencil";
  import RefreshCwIcon from "@lucide/svelte/icons/refresh-cw";
  import SearchIcon from "@lucide/svelte/icons/search";
  import Trash2Icon from "@lucide/svelte/icons/trash-2";
  import UndoIcon from "@lucide/svelte/icons/undo-2";
  import Amount from "$lib/components/Amount.svelte";
  import PageHeader from "$lib/components/app/page-header.svelte";
  import SuggestionCard from "$lib/components/bills/SuggestionCard.svelte";
  import { Badge } from "$lib/components/ui/badge";
  import { Button } from "$lib/components/ui/button";
  import * as Card from "$lib/components/ui/card";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu";
  import { Spinner } from "$lib/components/ui/spinner";
  import { KIND_LABELS, dueHint, type BillFormValues } from "$lib/bill-display";
  import type { FormErrors } from "$lib/form-errors";
  import { submitHandler } from "$lib/form-submit";
  import { minor } from "$lib/money";
  import type { BillWithStatus } from "$lib/server/bills/status";
  import type { SuggestionView } from "$lib/server/bills/suggestions";
  import { usePreferences } from "$lib/preferences.svelte";
  import { cn } from "$lib/utils";

  const prefs = usePreferences();

  let {
    bill,
    suggestions,
    findLabel,
    onFind,
    onEdit,
    onDelete,
    onReread,
  }: {
    bill: BillWithStatus;
    suggestions: SuggestionView[];
    findLabel: string;
    onFind: () => void;
    onEdit: () => void;
    onDelete: () => void;
    onReread: (
      draft: Partial<BillFormValues>,
      source: "qr" | "text" | "none",
    ) => void;
  } = $props();

  const hint = $derived(dueHint(bill)?.toLowerCase() ?? null);
  const unsettled = $derived(
    bill.status !== "paid" && bill.status !== "cancelled",
  );

  const tone = $derived(
    bill.status === "paid"
      ? "text-emerald-700 dark:text-emerald-400"
      : bill.status === "cancelled"
        ? "text-muted-foreground"
        : bill.overdue
          ? "text-destructive"
          : "text-foreground",
  );
  const StateIcon = $derived(
    bill.status === "paid"
      ? CircleCheckIcon
      : bill.status === "cancelled"
        ? BanIcon
        : bill.overdue
          ? CircleAlertIcon
          : ClockIcon,
  );

  let suggestionList = $state<HTMLUListElement>();
  let statusLine = $state<HTMLParagraphElement>();

  function focusNextAnswer() {
    (
      suggestionList?.querySelector<HTMLElement>('button[type="submit"]') ??
      statusLine
    )?.focus();
  }

  let cancelForm = $state<HTMLFormElement>();
  let rereadForm = $state<HTMLFormElement>();
  let toggling = $state(false);
  let rereading = $state(false);
  let cancelErrors = $state<NonNullable<FormErrors>>({});
  let rereadError = $state("");
  const messages = $derived([
    ...Object.values(cancelErrors).flat(),
    ...(rereadError ? [rereadError] : []),
  ]);

  const toggleCancel = submitHandler({
    setPending: (v) => (toggling = v),
    setErrors: (e) => (cancelErrors = e),
    knownFields: [],
    onSuccessData: (d) =>
      toast.success(
        d?.action === "uncancel" ? "Bill restored" : "Bill cancelled",
      ),
  });

  const reread: SubmitFunction = () => {
    rereading = true;
    rereadError = "";
    return async ({ result }) => {
      rereading = false;
      if (result.type === "success" && result.data?.draft) {
        onReread(
          result.data.draft as Partial<BillFormValues>,
          (
            result.data.extraction as
              { source?: "qr" | "text" | "none" } | undefined
          )?.source ?? "none",
        );
      } else if (result.type === "failure") {
        const errors = (result.data?.errors ?? {}) as Record<string, string[]>;
        rereadError =
          Object.values(errors).flat().join(" ") ||
          "Could not read the PDF again.";
      } else {
        console.error("re-read failed");
        rereadError = "Something went wrong. Please try again.";
        toast.error(rereadError);
      }
    };
  };
</script>

{#snippet kind()}
  <Badge variant="outline">{KIND_LABELS.credit_note}</Badge>
{/snippet}

<PageHeader
  title={bill.creditorName ?? "Unnamed bill"}
  back={{ href: resolve("/(app)/bills"), label: "Bills" }}
  description={bill.kind === "credit_note" ? kind : undefined}
  menuDisabled={toggling || rereading}
>
  {#snippet actions()}
    <Button
      variant="outline"
      class="max-sm:size-10"
      onclick={onEdit}
      aria-label="Edit bill"
    >
      <PencilIcon /> <span class="max-sm:hidden">Edit</span>
    </Button>
  {/snippet}
  {#snippet menu()}
    {#if !unsettled}
      <DropdownMenu.Item onSelect={onFind}>
        <LinkIcon />
        {findLabel}
      </DropdownMenu.Item>
    {/if}
    {#if bill.documentId}
      <DropdownMenu.Item onSelect={() => rereadForm?.requestSubmit()}>
        <RefreshCwIcon /> Read the PDF again
      </DropdownMenu.Item>
    {/if}
    {#if bill.kind === "invoice" && !bill.cancelled}
      <DropdownMenu.Item>
        {#snippet child({ props })}
          <a {...props} href="{resolve('/(app)/health')}?bill={bill.id}">
            <HeartPulseIcon /> Health cost
          </a>
        {/snippet}
      </DropdownMenu.Item>
    {/if}
    <DropdownMenu.Item>
      {#snippet child({ props })}
        <a
          {...props}
          href="{resolve('/(app)/settings/changes')}?type=bill&entity={bill.id}"
        >
          <HistoryIcon /> History
        </a>
      {/snippet}
    </DropdownMenu.Item>
    <DropdownMenu.Separator />
    <DropdownMenu.Item onSelect={() => cancelForm?.requestSubmit()}>
      {#if bill.cancelled}
        <UndoIcon /> Restore bill
      {:else}
        <BanIcon /> Cancel bill
      {/if}
    </DropdownMenu.Item>
    <DropdownMenu.Item variant="destructive" onSelect={onDelete}>
      <Trash2Icon /> Delete
    </DropdownMenu.Item>
  {/snippet}
</PageHeader>

<Card.Root>
  <Card.Content class="grid gap-4">
    <div class="grid gap-1.5">
      <p class="text-3xl font-semibold">
        {#if bill.amount !== null}
          <Amount value={bill.amount} currency={bill.currency} />
        {:else}
          <span class="text-muted-foreground text-lg font-normal">
            No fixed amount
          </span>
        {/if}
      </p>
      <p
        bind:this={statusLine}
        tabindex="-1"
        class={cn(
          "focus-visible:ring-ring/50 flex items-start gap-2 rounded-md font-medium outline-none focus-visible:ring-[3px]",
          tone,
        )}
      >
        <StateIcon class="mt-1 size-4 shrink-0" aria-hidden="true" />
        <span>
          {#if bill.status === "paid"}
            {bill.kind === "credit_note"
              ? "Money received"
              : "Paid"}{bill.lastPaymentDate
              ? ` on ${prefs.date(bill.lastPaymentDate)}`
              : ""}
          {:else if bill.status === "cancelled"}
            Cancelled
          {:else if bill.status === "credit_due"}
            {#if bill.remaining !== null && bill.settled !== 0}
              <Amount value={bill.remaining} currency={bill.currency} /> still waiting
              for refund
            {:else}
              Waiting for refund
            {/if}
          {:else if bill.status === "overpaid"}
            <Amount
              value={minor(bill.settled - (bill.amount ?? 0))}
              currency={bill.currency}
            />
            {bill.kind === "invoice"
              ? "paid too much, waiting for refund"
              : "more came back than expected"}
          {:else if bill.status === "partially_paid" && bill.remaining !== null}
            <Amount value={bill.remaining} currency={bill.currency} /> still to pay{hint
              ? `, ${hint}`
              : ""}
          {:else if bill.overdue}
            Not paid{hint ? `, ${hint}` : ""}
          {:else}
            Not paid yet{hint ? `, ${hint}` : ""}
          {/if}
        </span>
      </p>
      <p class="text-muted-foreground text-sm">
        {bill.dueDate ? `Due ${prefs.date(bill.dueDate)}` : "No due date"}
        {#if bill.invoiceNumber}
          <span class="break-all">· No. {bill.invoiceNumber}</span>
        {/if}
      </p>
    </div>

    {#if rereading}
      <p
        class="text-muted-foreground flex items-center gap-2 text-sm"
        role="status"
      >
        <Spinner /> Reading the PDF…
      </p>
    {/if}
    {#each messages as message (message)}
      <p class="text-destructive text-sm" role="alert">{message}</p>
    {/each}

    {#if suggestions.length > 0}
      <div class="grid gap-3 border-t pt-4">
        <h2 class="font-medium">
          {suggestions.length === 1
            ? "Did this payment pay it?"
            : "Did one of these payments pay it?"}
        </h2>
        <ul bind:this={suggestionList} class="divide-y rounded-lg border">
          {#each suggestions as suggestion, i (suggestion.transactionId)}
            <SuggestionCard
              suggestions={[suggestion]}
              showBill={false}
              includeBillId={false}
              confirmVariant={i === 0 ? "default" : "outline"}
              billRemaining={bill.remaining}
              confirmAction="?/allocate"
              dismissAction="?/dismissSuggestion"
              onAnswered={focusNextAnswer}
            />
          {/each}
        </ul>
        <Button variant="ghost" size="sm" class="w-fit" onclick={onFind}>
          <SearchIcon /> Pick a different payment
        </Button>
      </div>
    {:else if unsettled}
      <div class="grid gap-2 border-t pt-4">
        <Button class="w-full sm:w-fit" onclick={onFind}>
          <SearchIcon />
          {findLabel}
        </Button>
        {#if bill.status === "open"}
          <p class="text-muted-foreground text-sm">
            Already paid? Pick the payment from your account.
          </p>
        {/if}
      </div>
    {/if}

    <form
      bind:this={cancelForm}
      method="POST"
      action={bill.cancelled ? "?/uncancel" : "?/cancel"}
      class="hidden"
      use:enhance={toggleCancel}
    ></form>
    {#if bill.documentId}
      <form
        bind:this={rereadForm}
        method="POST"
        action="?/reextract"
        class="hidden"
        use:enhance={reread}
      ></form>
    {/if}
  </Card.Content>
</Card.Root>
