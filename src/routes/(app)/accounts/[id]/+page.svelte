<script lang="ts">
  import InstitutionLogo from "$lib/components/InstitutionLogo.svelte";
  import { enhance } from "$app/forms";
  import { afterNavigate, replaceState } from "$app/navigation";
  import { resolve } from "$app/paths";
  import { page } from "$app/state";
  import { toast } from "svelte-sonner";
  import { untrack } from "svelte";
  import * as Dialog from "$lib/components/ui/dialog";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu";
  import { Badge } from "$lib/components/ui/badge";
  import { Button } from "$lib/components/ui/button";
  import AccountFormDialog from "$lib/components/AccountFormDialog.svelte";
  import { ACCOUNT_TYPE_LABELS } from "$lib/account-types";
  import Amount from "$lib/components/Amount.svelte";
  import ConfirmActionDialog from "$lib/components/ConfirmActionDialog.svelte";
  import { FULL_SHARE_BPS, formatShare, shareOf } from "$lib/money";
  import { submitHandler } from "$lib/form-submit";
  import { outcomeFromParams, transferSummary } from "$lib/transfer-ui";
  import ArchiveIcon from "@lucide/svelte/icons/archive";
  import ArchiveRestoreIcon from "@lucide/svelte/icons/archive-restore";
  import CheckIcon from "@lucide/svelte/icons/check";
  import ChevronLeftIcon from "@lucide/svelte/icons/chevron-left";
  import CopyIcon from "@lucide/svelte/icons/copy";
  import ExternalLinkIcon from "@lucide/svelte/icons/external-link";
  import HistoryIcon from "@lucide/svelte/icons/history";
  import MoreHorizontalIcon from "@lucide/svelte/icons/ellipsis";
  import PencilIcon from "@lucide/svelte/icons/pencil";
  import PlusIcon from "@lucide/svelte/icons/plus";
  import ScaleIcon from "@lucide/svelte/icons/scale";
  import Trash2Icon from "@lucide/svelte/icons/trash-2";
  import UploadIcon from "@lucide/svelte/icons/upload";
  import FillSuggestionBanner from "./FillSuggestionBanner.svelte";
  import HoldingsCard from "./HoldingsCard.svelte";
  import NeedsAmountCard from "./NeedsAmountCard.svelte";
  import PortfoliosCard from "./PortfoliosCard.svelte";
  import SnapshotsCard from "./SnapshotsCard.svelte";
  import TransactionForm from "./TransactionForm.svelte";
  import TransactionSheet from "./TransactionSheet.svelte";
  import TransactionsCard from "./TransactionsCard.svelte";
  import type { PageProps } from "./$types";
  import { usePreferences } from "$lib/preferences.svelte";

  const prefs = usePreferences();

  let { data }: PageProps = $props();

  const account = $derived(data.account);
  const portalUrl = $derived(
    account.websiteUrl ?? account.institution?.websiteUrl ?? null,
  );
  const currencyLocked = $derived(
    account.lastBookingDate !== null ||
      account.openingBalance !== 0 ||
      data.snapshots.length > 0 ||
      data.trades.length > 0 ||
      data.portfolios.some((p) => p.latestValue !== null),
  );

  let editOpen = $state(false);
  let deleteAccountOpen = $state(false);
  let addTxOpen = $state(false);
  let sheetOpen = $state(false);
  let selectedId = $state<string | null>(null);
  let deleteTxOpen = $state(false);
  let deletingTxId = $state("");
  let deletingMirror = $state(false);
  let archiveForm = $state<HTMLFormElement | null>(null);
  let checkedForm = $state<HTMLFormElement | null>(null);
  let archiving = $state(false);
  let balancesOpen = $state(false);

  const noPayments = $derived(
    data.transactions.total === 0 &&
      Object.values(data.filters).every((v) => v === ""),
  );
  // Accounts that live on recorded balances show them on the page; the rest keep them in the menu.
  const balancesInline = $derived(noPayments || account.type === "pension");
  /** The one button next to the balance; the empty list has its own. */
  const mainAction = $derived(
    noPayments ? null : account.lastImportAt !== null ? "import" : "add",
  );

  const selected = $derived(
    data.transactions.items.find((t) => t.id === selectedId) ??
      (data.focused?.id === selectedId ? data.focused : null),
  );

  // The external API links to ?tx=<id>: open that transaction once per link.
  const focusId = $derived(data.focused?.id ?? null);
  let handledFocus: string | null = null;
  let returnOnClose = false;
  $effect(() => {
    if (focusId && focusId !== handledFocus) {
      handledFocus = focusId;
      selectedId = focusId;
      sheetOpen = true;
      returnOnClose = untrack(
        () => !!(page.state as { fromPayments?: boolean }).fromPayments,
      );
    }
  });
  // Opened from the Payments list: closing goes back to it, as the back button does.
  $effect(() => {
    if (!sheetOpen && !deleteTxOpen && returnOnClose) {
      returnOnClose = false;
      history.back();
    }
  });

  afterNavigate(() => {
    // The import flow redirects here with ?imported=<id>; show it once, then
    // drop the param so a reload does not repeat the toast.
    if (page.url.searchParams.has("imported")) {
      const summary = transferSummary(outcomeFromParams(page.url.searchParams));
      toast.success(
        "Import complete",
        summary ? { description: summary } : undefined,
      );
      // The client router is not ready during the initial navigation.
      setTimeout(() => {
        replaceState(
          resolve("/(app)/accounts/[id]", { id: account.id }),
          page.state,
        );
      }, 0);
    }
  });

  async function copyIban(iban: string | null, copied = "IBAN copied") {
    if (!iban) return;
    try {
      await navigator.clipboard.writeText(iban);
      toast.success(copied);
    } catch (err) {
      console.error("clipboard write failed", err);
      toast.error("Could not copy the IBAN.");
    }
  }
  /** The IBAN the account is topped up through; pillar 3a shows its deposit IBAN with the portfolios. */
  const topUpIban = $derived(
    account.type === "pillar_3a" ? null : account.depositIban,
  );
</script>

<svelte:head>
  <title>{account.name} · Kept</title>
</svelte:head>

<div class="grid grid-cols-[minmax(0,1fr)] gap-6">
  <header class="grid gap-4">
    <Button
      variant="ghost"
      size="sm"
      href={resolve("/(app)/accounts")}
      class="text-muted-foreground -ms-2 w-fit"
    >
      <ChevronLeftIcon /> Accounts
    </Button>

    <div class="flex items-start justify-between gap-3">
      <div class="grid min-w-0 gap-1">
        <h1
          class="text-2xl font-semibold tracking-tight break-words md:text-3xl"
        >
          {account.name}
        </h1>
        <div
          class="text-muted-foreground flex flex-wrap items-center gap-x-2 gap-y-1 text-sm"
        >
          {#if account.institution}
            <InstitutionLogo institution={account.institution} size="sm" />
            <span>{account.institution.name}</span>
          {/if}
          {#if account.type !== "other"}
            {#if account.institution}
              <span aria-hidden="true">·</span>
            {/if}
            <span>{ACCOUNT_TYPE_LABELS[account.type]}</span>
          {/if}
          {#if account.archived}
            <Badge variant="outline">Archived</Badge>
          {/if}
        </div>
        {#if account.iban && prefs.ibanDisplay !== "hidden"}
          <div class="text-muted-foreground flex items-center gap-1 text-sm">
            <span class="min-w-0 font-mono text-xs break-all">
              {prefs.iban(account.iban)}
            </span>
            <Button
              variant="ghost"
              size="icon"
              onclick={() => copyIban(account.iban)}
              aria-label="Copy IBAN"
            >
              <CopyIcon />
            </Button>
          </div>
        {/if}
        {#if topUpIban && prefs.ibanDisplay !== "hidden"}
          <div class="text-muted-foreground flex items-center gap-1 text-sm">
            <span class="min-w-0 text-xs">
              Top up via
              <span class="font-mono break-all">{prefs.iban(topUpIban)}</span>
            </span>
            <Button
              variant="ghost"
              size="icon"
              onclick={() => copyIban(topUpIban, "Top-up IBAN copied")}
              aria-label="Copy top-up IBAN"
            >
              <CopyIcon />
            </Button>
          </div>
        {/if}
      </div>

      <DropdownMenu.Root>
        <DropdownMenu.Trigger>
          {#snippet child({ props })}
            <Button
              {...props}
              variant="outline"
              size="icon"
              class="size-10 shrink-0"
              aria-label="Account actions"
              disabled={archiving}
            >
              <MoreHorizontalIcon />
            </Button>
          {/snippet}
        </DropdownMenu.Trigger>
        <DropdownMenu.Content align="end" class="w-60">
          {#if mainAction !== "add"}
            <DropdownMenu.Item onSelect={() => (addTxOpen = true)}>
              <PlusIcon /> Add payment
            </DropdownMenu.Item>
          {/if}
          {#if mainAction !== "import"}
            <DropdownMenu.Item>
              {#snippet child({ props })}
                <a
                  href="{resolve('/(app)/import')}?account={account.id}"
                  {...props}
                >
                  <UploadIcon /> Import statement
                </a>
              {/snippet}
            </DropdownMenu.Item>
          {/if}
          {#if account.lastImportAt !== null}
            <DropdownMenu.Item>
              {#snippet child({ props })}
                <a
                  href={resolve("/(app)/accounts/[id]/imports", {
                    id: account.id,
                  })}
                  {...props}
                >
                  <HistoryIcon /> Import history
                </a>
              {/snippet}
            </DropdownMenu.Item>
          {/if}
          {#if account.lastImportAt !== null && !account.archived}
            <DropdownMenu.Item
              onSelect={() => checkedForm?.requestSubmit()}
              title="Nothing new to import: stop reminding me for now."
            >
              <CheckIcon /> Mark as up to date
            </DropdownMenu.Item>
          {/if}
          {#if !balancesInline}
            <DropdownMenu.Item onSelect={() => (balancesOpen = true)}>
              <ScaleIcon /> Recorded balances
            </DropdownMenu.Item>
          {/if}
          {#if portalUrl}
            <DropdownMenu.Item>
              {#snippet child({ props })}
                <a
                  href={portalUrl}
                  target="_blank"
                  rel="external noopener noreferrer"
                  {...props}
                >
                  <ExternalLinkIcon /> Open website
                </a>
              {/snippet}
            </DropdownMenu.Item>
          {/if}
          <DropdownMenu.Separator />
          <DropdownMenu.Item onSelect={() => (editOpen = true)}>
            <PencilIcon /> Edit account
          </DropdownMenu.Item>
          <DropdownMenu.Item onSelect={() => archiveForm?.requestSubmit()}>
            {#if account.archived}
              <ArchiveRestoreIcon /> Unarchive
            {:else}
              <ArchiveIcon /> Archive
            {/if}
          </DropdownMenu.Item>
          <DropdownMenu.Item
            variant="destructive"
            onSelect={() => (deleteAccountOpen = true)}
          >
            <Trash2Icon /> Delete account
          </DropdownMenu.Item>
        </DropdownMenu.Content>
      </DropdownMenu.Root>
    </div>

    <div class="flex flex-wrap items-end justify-between gap-x-4 gap-y-3">
      <div class="grid min-w-0 gap-1">
        <span class="sr-only">{data.value ? "Total" : "Balance"}</span>
        <Amount
          value={data.balance}
          currency={account.currency}
          class="text-4xl font-semibold tracking-tight"
        />
        {#if data.value}
          <div class="text-muted-foreground flex flex-wrap gap-x-1 text-sm">
            <span>
              Cash <Amount
                value={data.value.cash}
                currency={account.currency}
              />
            </span>
            {#if data.hasHoldings}
              <span aria-hidden="true">·</span>
              <span>
                Holdings <Amount
                  value={data.value.holdings}
                  currency={account.currency}
                />
              </span>
            {/if}
            {#if data.showPortfolios}
              <span aria-hidden="true">·</span>
              <span>
                Portfolios <Amount
                  value={data.value.portfolios}
                  currency={account.currency}
                />
              </span>
            {/if}
          </div>
          {#if data.hasHoldings && data.value.estimated}
            <div class="text-muted-foreground text-xs">
              Estimated: no exchange rate for some holdings.
            </div>
          {/if}
        {/if}
        {#if account.shareBps < FULL_SHARE_BPS}
          <div class="text-muted-foreground text-sm">
            My share ({formatShare(account.shareBps)})
            <Amount
              value={shareOf(data.balance, account.shareBps)}
              currency={account.currency}
              class="text-foreground"
            />{account.sharedWith ? ` · shared with ${account.sharedWith}` : ""}
          </div>
        {/if}
        {#if account.noticeMonths !== null}
          <div class="text-muted-foreground text-sm">
            {account.noticeMonths}
            {account.noticeMonths === 1 ? "month's" : "months'"} notice
            {#if account.freeWithdrawal !== null && account.freeWithdrawalPeriod !== null}
              ·
              <Amount
                value={account.freeWithdrawal}
                currency={account.currency}
              />
              per {account.freeWithdrawalPeriod} without notice
            {/if}
          </div>
        {/if}
      </div>
      {#if mainAction === "import"}
        <Button
          href="{resolve('/(app)/import')}?account={account.id}"
          class="h-10"
        >
          <UploadIcon /> Import statement
        </Button>
      {:else if mainAction === "add"}
        <Button class="h-10" onclick={() => (addTxOpen = true)}>
          <PlusIcon /> Add payment
        </Button>
      {/if}
    </div>
  </header>

  {#if data.transfers.fillSuggestion && !account.fillFromTransfers && !account.archived}
    <FillSuggestionBanner count={data.transfers.fillSuggestion.count} />
  {/if}

  {#if data.transfers.needsAmount.length > 0}
    <NeedsAmountCard items={data.transfers.needsAmount} />
  {/if}

  {#if data.value && data.hasHoldings}
    <HoldingsCard
      positions={data.value.positions}
      trades={data.trades}
      securities={data.securities}
      currency={account.currency}
      hasSnapshots={data.snapshots.length > 0}
    />
  {/if}

  {#if data.showPortfolios}
    <PortfoliosCard
      portfolios={data.portfolios}
      values={data.portfolioValues}
      currency={account.currency}
      depositIban={account.depositIban}
      contractNumber={account.contractNumber}
    />
  {/if}

  <TransactionsCard
    accountId={account.id}
    currency={account.currency}
    transactions={data.transactions}
    categories={data.categories}
    filters={data.filters}
    filterErrors={data.filterErrors}
    onSelect={(tx) => {
      selectedId = tx.id;
      sheetOpen = true;
    }}
    onAdd={() => (addTxOpen = true)}
  />

  <SnapshotsCard
    snapshots={data.snapshots}
    currency={account.currency}
    holdings={data.hasHoldings}
    portfolios={data.showPortfolios}
    inline={balancesInline}
    bind:open={balancesOpen}
  />
</div>

<form
  method="POST"
  action="?/markChecked"
  bind:this={checkedForm}
  class="hidden"
  use:enhance={submitHandler({
    setPending: (v) => (archiving = v),
    setErrors: (e) => {
      const message = Object.values(e).flat()[0];
      if (message) toast.error(message);
    },
    successMessage: "Marked as up to date",
  })}
></form>

<form
  method="POST"
  action={account.archived ? "?/unarchive" : "?/archive"}
  bind:this={archiveForm}
  class="hidden"
  use:enhance={submitHandler({
    setPending: (v) => (archiving = v),
    setErrors: (e) => {
      const message = Object.values(e).flat()[0];
      if (message) toast.error(message);
    },
    successMessage: account.archived
      ? "Account unarchived"
      : "Account archived",
  })}
></form>

<Dialog.Root bind:open={addTxOpen}>
  <Dialog.Content class="max-h-[90dvh] overflow-y-auto">
    <Dialog.Header>
      <Dialog.Title>Add payment</Dialog.Title>
      <Dialog.Description>
        For payments no bank statement contains, in {account.currency}.
      </Dialog.Description>
    </Dialog.Header>
    <TransactionForm
      action="?/addTransaction"
      currency={account.currency}
      submitLabel="Add payment"
      successMessage="Payment added"
      onSuccess={() => (addTxOpen = false)}
      onCancel={() => (addTxOpen = false)}
    />
  </Dialog.Content>
</Dialog.Root>

<TransactionSheet
  bind:open={sheetOpen}
  transaction={selected}
  links={selected ? (data.transactionLinks[selected.id] ?? []) : []}
  categories={data.categories}
  accountId={account.id}
  currency={account.currency}
  shareBps={account.shareBps}
  onDelete={(tx) => {
    deletingTxId = tx.id;
    deletingMirror = tx.source === "mirror";
    sheetOpen = false;
    deleteTxOpen = true;
  }}
/>

<ConfirmActionDialog
  bind:open={deleteTxOpen}
  title={deletingMirror ? "Remove this payment?" : "Delete this payment?"}
  description={deletingMirror
    ? "Kept added it from a transfer. It is removed, the balance is recalculated and it is not added again."
    : "This payment you added by hand is removed and the balance recalculated."}
  action="?/deleteTransaction"
  fields={{ transactionId: deletingTxId }}
  confirmLabel={deletingMirror ? "Remove" : "Delete"}
  successMessage={deletingMirror ? "Payment removed" : "Payment deleted"}
/>

<AccountFormDialog
  bind:open={editOpen}
  action="?/updateAccount"
  institutions={data.institutions}
  {account}
  {currencyLocked}
  mirrorCount={data.transfers.mirrorCount}
  hasPortfolios={data.portfolios.length > 0}
  hasTrades={data.trades.length > 0}
/>

<ConfirmActionDialog
  bind:open={deleteAccountOpen}
  title="Delete {account.name}?"
  description="All payments, recorded balances and portfolios of this account are deleted permanently, including imported ones. This cannot be undone. Archive the account instead to hide it and keep its history."
  action="?/deleteAccount"
  confirmText={account.name}
  confirmLabel="Delete account"
  successMessage="Account deleted"
/>
