<script lang="ts">
  import { resolve } from "$app/paths";
  import ExternalLinkIcon from "@lucide/svelte/icons/external-link";
  import Amount from "$lib/components/Amount.svelte";
  import ExternalLinks from "$lib/components/ExternalLinks.svelte";
  import CopyButton from "$lib/components/app/copy-button.svelte";
  import * as Card from "$lib/components/ui/card";
  import { minorToInput } from "$lib/amount-input";
  import { formatAddress } from "$lib/bill-display";
  import { formatIban } from "$lib/iban";
  import { formatReference } from "$lib/references";
  import { usePreferences } from "$lib/preferences.svelte";
  import PaymentCodeDialog from "./PaymentCodeDialog.svelte";
  import type { PageProps } from "./$types";

  const prefs = usePreferences();

  let { data }: { data: PageProps["data"] } = $props();

  const bill = $derived(data.bill);
  const externalUrl = $derived(
    bill.externalUrl && /^https?:\/\//i.test(bill.externalUrl)
      ? bill.externalUrl
      : null,
  );
  const expectedAccount = $derived(
    data.accounts.find((a) => a.id === bill.expectedAccountId)?.name ?? null,
  );
  const toPay = $derived(
    bill.status === "open" || bill.status === "partially_paid",
  );
  const payable = $derived.by(() => {
    const open = bill.remaining ?? bill.amount;
    return toPay && open !== null && open > 0 ? open : null;
  });
  const warnings = $derived(
    toPay || bill.status === "credit_due"
      ? (bill.extraction?.warnings ?? [])
      : [],
  );
  const moreSlips = $derived(
    data.slipsWithoutBill > 0 && bill.status !== "cancelled"
      ? bill.documentId
      : null,
  );
  const address = $derived(formatAddress(bill));
  const payByFile = $derived(toPay && bill.kind === "invoice");
  const hasCode = $derived(
    toPay && !!bill.documentId && bill.extraction?.source === "qr",
  );
  const hasDetails = $derived(
    !!(
      hasCode ||
      payable !== null ||
      warnings.length > 0 ||
      moreSlips ||
      (bill.creditorIban && prefs.ibanDisplay !== "hidden") ||
      address ||
      bill.reference ||
      bill.message ||
      bill.issueDate ||
      expectedAccount ||
      bill.taxYear ||
      bill.notes ||
      externalUrl ||
      data.links.length > 0
    ),
  );

  let showIban = $state(false);
</script>

{#snippet copy(value: string, what: string, copiedMessage: string)}
  {#if toPay}
    <CopyButton
      {value}
      label="Copy {what}"
      {copiedMessage}
      iconOnly
      variant="ghost"
      class="-my-1.5 ms-auto size-8 shrink-0"
    />
  {/if}
{/snippet}

{#if hasDetails}
  <Card.Root>
    <Card.Header class="flex flex-row items-center justify-between gap-2">
      <h2 class="text-base leading-none font-semibold">Details</h2>
      {#if hasCode}
        <PaymentCodeDialog billId={bill.id} />
      {/if}
    </Card.Header>
    <Card.Content>
      <dl class="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-2 text-sm">
        {#if payable !== null}
          <dt class="text-muted-foreground">Amount to pay</dt>
          <dd class="flex items-center gap-2">
            <Amount value={payable} currency={bill.currency} />
            {@render copy(
              minorToInput(payable, bill.currency),
              "amount",
              "Amount copied",
            )}
          </dd>
        {/if}
        {#if bill.creditorIban && prefs.ibanDisplay !== "hidden"}
          <dt class="text-muted-foreground">IBAN</dt>
          <dd class="flex items-center gap-2">
            <span class="flex min-w-0 flex-wrap items-center gap-2">
              <span class="min-w-0 font-mono break-all">
                {showIban
                  ? formatIban(bill.creditorIban)
                  : prefs.iban(bill.creditorIban)}
              </span>
              {#if prefs.ibanDisplay === "masked"}
                <button
                  type="button"
                  class="text-muted-foreground text-xs underline"
                  aria-pressed={showIban}
                  aria-label={showIban ? "Hide full IBAN" : "Show full IBAN"}
                  onclick={() => (showIban = !showIban)}
                >
                  {showIban ? "hide" : "show"}
                </button>
              {/if}
            </span>
            {@render copy(bill.creditorIban, "IBAN", "IBAN copied")}
          </dd>
        {/if}
        {#if address}
          <dt class="text-muted-foreground">Address</dt>
          <dd class="break-words">{address}</dd>
        {/if}
        {#if bill.reference}
          <dt class="text-muted-foreground">Reference</dt>
          <dd class="flex items-center gap-2">
            <span class="min-w-0 font-mono break-all">
              {formatReference(bill.reference)}
            </span>
            {@render copy(bill.reference, "reference", "Reference copied")}
          </dd>
        {/if}
        {#if bill.message}
          <dt class="text-muted-foreground">Message</dt>
          <dd class="flex items-center gap-2">
            <span class="min-w-0 break-words">{bill.message}</span>
            {@render copy(bill.message, "message", "Message copied")}
          </dd>
        {/if}
        {#if bill.issueDate}
          <dt class="text-muted-foreground">Issued</dt>
          <dd>{prefs.date(bill.issueDate)}</dd>
        {/if}
        {#if expectedAccount}
          <dt class="text-muted-foreground">Pays from</dt>
          <dd class="break-words">{expectedAccount}</dd>
        {/if}
        {#if bill.taxYear}
          <dt class="text-muted-foreground">Tax year</dt>
          <dd class="tabular-nums">{bill.taxYear}</dd>
        {/if}
        {#if bill.notes}
          <dt class="text-muted-foreground">Notes</dt>
          <dd class="break-words whitespace-pre-line">{bill.notes}</dd>
        {/if}
        {#if externalUrl}
          <dt class="text-muted-foreground">Source</dt>
          <dd>
            <a
              href={externalUrl}
              target="_blank"
              rel="external noopener noreferrer"
              class="inline-flex items-center gap-1 underline"
            >
              Open source document <ExternalLinkIcon class="size-3.5" />
            </a>
          </dd>
        {/if}
        {#if data.links.length > 0}
          <dt class="text-muted-foreground">Links</dt>
          <dd class="min-w-0">
            <ExternalLinks links={data.links} prefix={false} />
          </dd>
        {/if}
        {#if warnings.length > 0 || moreSlips}
          <dt class="text-muted-foreground">From the PDF</dt>
          <dd class="grid min-w-0 gap-1">
            {#each warnings as warning, i (i)}
              <p class="text-muted-foreground break-words">{warning}</p>
            {/each}
            {#if moreSlips}
              <a
                class="w-fit underline underline-offset-2"
                href="{resolve(
                  '/(app)/bills/new',
                )}?document={encodeURIComponent(moreSlips)}"
              >
                Add a bill for another slip
              </a>
            {/if}
          </dd>
        {/if}
      </dl>
      {#if payByFile}
        <a
          href="{resolve('/(app)/bills/pay')}?bill={bill.id}"
          class="text-muted-foreground hover:text-foreground focus-visible:ring-ring/50 mt-2 flex min-h-10 w-fit items-center rounded-md text-sm underline underline-offset-2 outline-none focus-visible:ring-[3px]"
        >
          Pay with a file
        </a>
      {/if}
    </Card.Content>
  </Card.Root>
{/if}
