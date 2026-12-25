<script lang="ts">
  import FoldChevron from "$lib/components/app/fold-chevron.svelte";
  import * as Sheet from "$lib/components/ui/sheet";
  import { Badge } from "$lib/components/ui/badge";
  import { Button } from "$lib/components/ui/button";
  import Amount from "$lib/components/Amount.svelte";
  import CategorySelect from "$lib/components/CategorySelect.svelte";
  import ExternalLinks from "$lib/components/ExternalLinks.svelte";
  import TransactionForm from "$lib/components/payments/TransactionForm.svelte";

  import { formatIban } from "$lib/iban";
  import { resolve } from "$app/paths";
  import { FULL_SHARE_BPS, shareOf } from "$lib/money";
  import Trash2Icon from "@lucide/svelte/icons/trash-2";
  import TaxYearTag from "./TaxYearTag.svelte";
  import DeductionYearTag from "./DeductionYearTag.svelte";
  import SplitSection from "./SplitSection.svelte";
  import TransferSection from "./TransferSection.svelte";
  import ReceiptsSection from "./ReceiptsSection.svelte";
  import { paymentTitle } from "../../payments/payment-rows";
  import type { PageData } from "./$types";
  import { usePreferences } from "$lib/preferences.svelte";

  const prefs = usePreferences();

  type Tx = PageData["transactions"]["items"][number];

  let {
    open = $bindable(false),
    transaction,
    links = [],
    receipts = [],
    categories,
    accountId,
    currency,
    shareBps = FULL_SHARE_BPS,
    ownTransfer,
    onDelete,
  }: {
    open?: boolean;
    transaction: Tx | null;
    links?: { id: string; label: string; url: string; source: string }[];
    receipts?: PageData["receipts"][string];
    categories: PageData["categories"];
    accountId: string;
    currency: string;
    shareBps?: number;
    ownTransfer: boolean;
    onDelete: (tx: Tx) => void;
  } = $props();

  let showIban = $state(false);

  $effect(() => {
    void transaction?.id;
    showIban = false;
  });

  const imported = $derived(transaction?.source === "import");
  const mirror = $derived(transaction?.source === "mirror");
  /** Imported rows and mirrors can only have their note changed. */
  const locked = $derived(imported || mirror);
  const hasTax = $derived(
    transaction != null &&
      (transaction.taxYear !== null || transaction.deductionYear !== null),
  );
</script>

<Sheet.Root bind:open>
  <Sheet.Content class="w-full overflow-y-auto sm:max-w-md">
    {#if transaction}
      <Sheet.Header class="pe-12">
        <Sheet.Title class="break-words">
          {paymentTitle(transaction)}
        </Sheet.Title>
        <Sheet.Description class="flex flex-col gap-1">
          <span class="flex flex-wrap items-center gap-2">
            {prefs.date(transaction.bookingDate)}
            {#if transaction.source === "manual"}
              <Badge variant="secondary">Added by hand</Badge>
            {/if}
            {#if transaction.reversal}
              <Badge variant="outline">Reversal</Badge>
            {/if}
          </span>
          <Amount
            value={transaction.amount}
            {currency}
            flow
            class="text-foreground text-2xl font-semibold"
          />
          {#if shareBps < FULL_SHARE_BPS}
            <span class="text-xs">
              My share
              <Amount
                value={shareOf(transaction.amount, shareBps)}
                {currency}
                flow
              />
            </span>
          {/if}
        </Sheet.Description>
      </Sheet.Header>

      <div class="grid gap-5 px-4 pb-4">
        <ExternalLinks {links} />

        <div class="grid gap-1.5">
          <span class="text-sm leading-none font-medium" aria-hidden="true">
            Category
          </span>
          {#key transaction.id}
            <CategorySelect
              transactionId={transaction.id}
              categoryId={transaction.categoryId}
              {categories}
              class="[&_[data-slot=native-select-wrapper]]:w-full [&_[data-slot=native-select]]:h-10 [&_[data-slot=native-select]]:text-sm"
            />
          {/key}
          {#key transaction.id}
            <SplitSection {transaction} {categories} {currency} {ownTransfer} />
          {/key}
        </div>

        {#if !mirror}
          {#key transaction.id}
            <ReceiptsSection
              {accountId}
              transactionId={transaction.id}
              {receipts}
            />
          {/key}
        {/if}

        {#if locked}
          <dl
            class="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-2 text-sm"
          >
            {#if transaction.counterpartyName}
              <dt class="text-muted-foreground">
                {transaction.amount < 0 ? "Paid to" : "From"}
              </dt>
              <dd class="break-words">{transaction.counterpartyName}</dd>
            {/if}
            {#if transaction.description}
              <dt class="text-muted-foreground">Description</dt>
              <dd class="break-words">{transaction.description}</dd>
            {/if}
            {#if transaction.valueDate && transaction.valueDate !== transaction.bookingDate}
              <dt class="text-muted-foreground">Value date</dt>
              <dd>{prefs.date(transaction.valueDate)}</dd>
            {/if}
            {#if transaction.counterpartyIban && prefs.ibanDisplay !== "hidden"}
              <dt class="text-muted-foreground">IBAN</dt>
              <dd class="flex flex-wrap items-center gap-2">
                <span class="font-mono break-all">
                  {showIban
                    ? formatIban(transaction.counterpartyIban)
                    : prefs.iban(transaction.counterpartyIban)}
                </span>
                {#if prefs.ibanDisplay === "masked"}
                  <button
                    type="button"
                    class="text-muted-foreground text-xs underline"
                    onclick={() => (showIban = !showIban)}
                  >
                    {showIban ? "hide" : "show"}
                  </button>
                {/if}
              </dd>
            {/if}
            {#if transaction.reference}
              <dt class="text-muted-foreground">Reference</dt>
              <dd class="font-mono break-all">
                {transaction.reference}
                {#if transaction.referenceType}
                  <span class="text-muted-foreground">
                    ({transaction.referenceType})
                  </span>
                {/if}
              </dd>
            {/if}
            {#if transaction.originalAmount !== null && transaction.originalCurrency}
              <dt class="text-muted-foreground">Original</dt>
              <dd class="tabular-nums">
                <Amount
                  value={transaction.originalAmount}
                  currency={transaction.originalCurrency}
                />
              </dd>
            {/if}
          </dl>
          {#if mirror}
            <p class="text-muted-foreground text-xs">
              Kept added this from a transfer{transaction.mirrorOf
                ? ` in ${transaction.mirrorOf.accountName}`
                : ""}. A bank statement that contains it will replace it.
            </p>
            {#if transaction.mirrorOf?.noBankCounterpart}
              <p
                class="rounded-md border border-amber-500/50 bg-amber-500/10 p-2 text-xs text-amber-900 dark:text-amber-200"
              >
                Your bank statement covers this date but does not contain this
                payment. Check it with your bank.
              </p>
            {/if}
          {:else}
            <p class="text-muted-foreground text-xs">
              From a bank statement. To remove it, undo the import in
              <a
                class="underline underline-offset-2"
                href={resolve("/(app)/accounts/[id]/imports", {
                  id: accountId,
                })}
              >
                import history
              </a>.
            </p>
          {/if}
        {/if}

        {#key transaction.id}
          <TransactionForm
            action="?/updateTransaction"
            {currency}
            {transaction}
            noteOnly={locked}
            submitLabel={locked ? "Save note" : "Save"}
            successMessage="Payment updated"
            onSuccess={() => (open = false)}
          />
        {/key}

        {#key transaction.id + ":" + (transaction.transfer?.id ?? "")}
          <TransferSection {transaction} />
        {/key}

        {#key transaction.id}
          <details class="rounded-lg border" open={hasTax}>
            <summary
              class="focus-visible:ring-ring/50 flex min-h-10 cursor-pointer list-none items-center gap-2 rounded-lg px-3 text-sm font-medium outline-none focus-visible:ring-[3px] [&::-webkit-details-marker]:hidden"
            >
              <FoldChevron />
              Tax options
            </summary>
            <div class="grid gap-3 px-3 pb-3">
              {#key transaction.id + ":" + transaction.taxYear}
                <TaxYearTag
                  transactionId={transaction.id}
                  taxYear={transaction.taxYear}
                />
              {/key}
              {#key transaction.id + ":" + transaction.deductionYear}
                <DeductionYearTag
                  transactionId={transaction.id}
                  deductionYear={transaction.deductionYear}
                />
              {/key}
            </div>
          </details>
        {/key}

        {#if !imported}
          <Button
            type="button"
            variant="ghost"
            class="text-destructive justify-self-start"
            onclick={() => transaction && onDelete(transaction)}
          >
            <Trash2Icon />
            {mirror ? "Remove" : "Delete payment"}
          </Button>
        {/if}
      </div>
    {/if}
  </Sheet.Content>
</Sheet.Root>
