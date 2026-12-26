<script lang="ts">
  import FoldChevron from "$lib/components/app/fold-chevron.svelte";
  import { enhance } from "$app/forms";
  import { refreshAll } from "$app/navigation";
  import { resolve } from "$app/paths";
  import { page } from "$app/state";
  import { SvelteSet } from "svelte/reactivity";
  import CircleAlertIcon from "@lucide/svelte/icons/circle-alert";
  import TriangleAlertIcon from "@lucide/svelte/icons/triangle-alert";
  import * as Alert from "$lib/components/ui/alert";
  import { Button } from "$lib/components/ui/button";
  import { Spinner } from "$lib/components/ui/spinner";
  import Amount from "$lib/components/Amount.svelte";
  import FormAlert from "$lib/components/app/form-alert.svelte";
  import PageHeader from "$lib/components/app/page-header.svelte";
  import LocalTime from "$lib/components/import/LocalTime.svelte";
  import { formError } from "$lib/form-errors";
  import { foldErrors, submitHandler } from "$lib/form-submit";
  import { FORMAT_LABELS, formatPeriod, plural } from "$lib/import-ui";
  import { usePreferences } from "$lib/preferences.svelte";
  import { cn } from "$lib/utils";
  import { untrack } from "svelte";
  import type { PreviewRowView, RowStatus } from "$lib/server/imports";
  import Pager from "../../payments/Pager.svelte";
  import PaymentList from "../../payments/PaymentList.svelte";
  import { paymentTitle, type PaymentRow } from "../../payments/payment-rows";
  import ManualMatches from "./ManualMatches.svelte";
  import type { PageProps } from "./$types";

  const SAMPLE_SIZE = 5;
  const barButton = "h-auto min-h-10 w-full break-words whitespace-normal";

  const prefs = usePreferences();

  let { data, form }: PageProps = $props();

  let confirming = $state(false);
  let cancelling = $state(false);
  let confirmErrors = $state<Record<string, string[]>>({});
  let cancelErrors = $state<Record<string, string[]>>({});

  /** Payments added by hand that the user unticked: kept next to the one in the file. */
  const separate = new SvelteSet<string>();
  const alreadyAdded = $derived(
    data.manualMatches.filter((m) => !separate.has(m.manual.id)).length,
  );

  let moving = $state(false);
  let moveErrors = $state<Record<string, string[]>>(
    untrack(() =>
      form?.action === "changeAccount" ? foldErrors(form.errors, []) : {},
    ),
  );

  const busy = $derived(confirming || cancelling || moving);
  const isTabular = $derived(data.format === "csv" || data.format === "xlsx");
  const mappingHref = $derived(
    resolve("/(app)/import/[pendingId]/mapping", {
      pendingId: data.pendingId,
    }),
  );
  const warningCount = $derived(
    data.warnings.length + data.balanceWarnings.length,
  );
  const otherErrors = $derived(
    data.errors.filter((e) => e !== "mapping_required"),
  );
  const nothingNew = $derived(data.canConfirm && data.counts.new === 0);
  // A file that cannot be opened at all is not something the column setup can mend.
  const unreadable = $derived(
    otherErrors.some((e) =>
      /^(Unterminated quoted|XLSX |File is (empty|a legacy|not an XLSX))/.test(
        e,
      ),
    ),
  );
  // A spreadsheet whose rows cannot be read can usually be fixed in the column setup.
  const fixColumns = $derived(
    data.needsMapping ||
      (isTabular && !data.canConfirm && data.counts.total === 0 && !unreadable),
  );
  // Nothing left to do here but leave.
  const deadEnd = $derived(!data.canConfirm && !fixColumns);
  const brandNew = $derived(data.counts.new - data.counts.replacesMirror);

  const heading = $derived.by(() => {
    if (data.needsMapping) return "Set up the columns first";
    if (!data.canConfirm) return "This file cannot be imported";
    if (data.counts.total === 0) return "No payments found";
    if (data.counts.new === 0) return "Nothing new to import";
    if (data.counts.new === alreadyAdded) return "No new payments";
    return plural(data.counts.new - alreadyAdded, "new payment");
  });

  const facts = $derived(
    [
      data.counts.duplicate > 0
        ? `${data.counts.duplicate} already there`
        : null,
      alreadyAdded > 0 ? `${alreadyAdded} you added by hand` : null,
      data.counts.replacesMirror > 0
        ? `${data.counts.replacesMirror} replacing ${data.counts.replacesMirror === 1 ? "a filled-in transfer" : "filled-in transfers"}`
        : null,
      `into ${data.account.name}`,
    ]
      .filter(Boolean)
      .join(" · "),
  );

  const period = $derived(
    data.statement && (data.statement.fromDate || data.statement.toDate)
      ? formatPeriod(
          data.statement.fromDate,
          data.statement.toDate,
          prefs.locale,
        )
      : null,
  );

  const STATUS: Record<RowStatus, string> = {
    new: "New",
    replaces_mirror: "Replaces a transfer Kept filled in",
    replaces_manual: "You added this by hand",
    duplicate: "Already there",
    duplicate_in_file: "Listed twice in the file",
  };

  const expanded = $derived(
    page.url.searchParams.has("show") || data.filter !== "all" || data.page > 1,
  );

  const newRows = $derived(
    data.rows.filter(
      (r) => r.status === "new" || r.status === "replaces_mirror",
    ),
  );

  function toRow(row: PreviewRowView, labelNew: boolean): PaymentRow {
    const tx = row.tx;
    return {
      id: String(row.index),
      date: tx.bookingDate,
      title: paymentTitle(tx),
      extra:
        [tx.counterpartyName ? tx.description : null, tx.reference]
          .filter(Boolean)
          .join(" · ") || null,
      meta: row.status === "new" && !labelNew ? [] : [STATUS[row.status]],
      amount: tx.amount,
      currency: tx.currency,
      muted: row.status === "duplicate" || row.status === "duplicate_in_file",
    };
  }

  const sample = $derived(
    newRows.slice(0, SAMPLE_SIZE).map((r) => toRow(r, false)),
  );

  const filters = $derived([
    { value: "all", label: "All", count: data.counts.total },
    { value: "new", label: "New", count: brandNew },
    ...(data.counts.replacesMirror > 0
      ? [
          {
            value: "replaces_mirror",
            label: "Replacing",
            count: data.counts.replacesMirror,
          },
        ]
      : []),
    {
      value: "duplicate",
      label: "Already there",
      count: data.counts.duplicate,
    },
  ]);

  function query(filter: string, pageNumber: number) {
    const parts = ["show=all"];
    if (filter !== "all") parts.push(`filter=${filter}`);
    if (pageNumber > 1) parts.push(`page=${pageNumber}`);
    return `?${parts.join("&")}`;
  }

  function pageHref(pageNumber: number) {
    return (
      resolve("/(app)/import/[pendingId]", { pendingId: data.pendingId }) +
      query(data.filter, pageNumber)
    );
  }
</script>

<svelte:head>
  <title>Check import · Kept</title>
</svelte:head>

{#snippet description()}
  <span class="text-foreground block text-base break-words">{facts}</span>
  <span class="block">
    <span class="break-all">{data.fileName}</span>
    {#if period}· {period}{/if}
  </span>
{/snippet}

<div class="grid max-w-3xl grid-cols-[minmax(0,1fr)] gap-5">
  <PageHeader title={heading} {description} />

  {#if data.alreadyImportedAt}
    <p class="text-muted-foreground text-sm">
      This exact file was imported before, on <LocalTime
        ms={data.alreadyImportedAt}
        mode="datetime"
      />. Only payments that are not in the account yet are added.
    </p>
  {/if}

  {#if warningCount > 0}
    <Alert.Root
      class="border-amber-500/50 bg-amber-500/10 text-amber-900 dark:text-amber-200"
    >
      <TriangleAlertIcon />
      <Alert.Title>Check before you import</Alert.Title>
      <Alert.Description class="text-inherit">
        <ul class={cn(warningCount > 1 && "list-disc ps-4")}>
          {#each data.warnings as warning (warning)}
            <li>{warning}</li>
          {/each}
          {#each data.balanceWarnings as w (w.code)}
            <li>
              {#if w.code === "opening_mismatch"}
                The file starts at <Amount
                  value={w.fileAmount}
                  currency={w.currency}
                />
                on {prefs.date(w.date)}, but Kept has
                <Amount value={w.ledgerAmount} currency={w.currency} /> at the end
                of the day before.
              {:else}
                After this import Kept would show
                <Amount value={w.ledgerAmount} currency={w.currency} /> on
                {prefs.date(w.date)}, but the file says
                <Amount value={w.fileAmount} currency={w.currency} />.
              {/if}
              Some payments may be missing.
            </li>
          {/each}
        </ul>
      </Alert.Description>
    </Alert.Root>
  {/if}

  {#if data.needsMapping}
    <p class="text-sm">
      Kept needs to know which columns hold the date and the amount. You only do
      this once for this account.
    </p>
  {/if}

  {#if fixColumns && !data.needsMapping}
    <p class="text-sm">
      If your bank changed its export, check the column setup again.
    </p>
  {/if}

  {#if otherErrors.length > 0}
    <Alert.Root variant="destructive" class="border-destructive/40">
      <CircleAlertIcon />
      <Alert.Description>
        <ul class={cn(otherErrors.length > 1 && "list-disc ps-4")}>
          {#each otherErrors as error (error)}
            <li class="break-words">{error}</li>
          {/each}
        </ul>
      </Alert.Description>
    </Alert.Root>
  {/if}

  {#if data.canConfirm && data.manualMatches.length > 0}
    <ManualMatches matches={data.manualMatches} {separate} />
  {/if}

  {#if data.counts.total > 0}
    <section
      class="grid grid-cols-[minmax(0,1fr)] gap-3"
      aria-label="Payments in the file"
    >
      {#if !expanded}
        {#if sample.length > 0}
          <PaymentList rows={sample} groupByDay={false} />
        {/if}
        <div class="flex flex-wrap gap-x-5 gap-y-1 text-sm">
          {#if sample.length === 0 && data.counts.new > data.counts.replacesManual}
            <a
              class="py-2 font-medium underline underline-offset-4"
              href="{resolve('/(app)/import/[pendingId]', {
                pendingId: data.pendingId,
              })}{query('new', 1)}"
              data-sveltekit-reset="false"
            >
              See the new payments
            </a>
          {/if}
          {#if data.counts.total > sample.length}
            <a
              class="py-2 font-medium underline underline-offset-4"
              href="{resolve('/(app)/import/[pendingId]', {
                pendingId: data.pendingId,
              })}{query('all', 1)}"
              data-sveltekit-reset="false"
            >
              Show all {data.counts.total} payments in the file
            </a>
          {/if}
        </div>
      {:else}
        <nav
          class="bg-muted text-muted-foreground flex max-w-full items-center gap-1 justify-self-start overflow-x-auto rounded-lg p-1"
          aria-label="Filter payments"
        >
          {#each filters as tab (tab.value)}
            <a
              href="{resolve('/(app)/import/[pendingId]', {
                pendingId: data.pendingId,
              })}{query(tab.value, 1)}"
              aria-current={data.filter === tab.value ? "page" : undefined}
              class={cn(
                "inline-flex h-9 items-center rounded-md px-3 text-sm font-medium whitespace-nowrap",
                data.filter === tab.value
                  ? "bg-background text-foreground dark:bg-input/40 shadow-sm"
                  : "hover:text-foreground",
              )}
              data-sveltekit-reset="false"
            >
              {tab.label} ({tab.count})
            </a>
          {/each}
        </nav>
        {#if data.rows.length === 0}
          <p
            class="text-muted-foreground rounded-lg border border-dashed p-6 text-center text-sm"
          >
            No payments in this list.
          </p>
        {:else}
          <PaymentList
            rows={data.rows.map((r) => toRow(r, true))}
            groupByDay={false}
          />
          <Pager
            page={data.page}
            pageSize={data.pageSize}
            pageCount={data.pageCount}
            total={data.filteredTotal}
            href={pageHref}
          />
        {/if}
      {/if}
    </section>
  {/if}

  {#if isTabular && (data.canConfirm || data.counts.total > 0)}
    <p class="text-muted-foreground text-sm">
      Dates or amounts wrong, or money in and out the wrong way round?
      <a
        class="text-foreground font-medium underline underline-offset-4"
        href={mappingHref}
      >
        Change the column setup
      </a>
    </p>
  {/if}

  {#if !data.needsMapping}
    <details class="rounded-lg border">
      <summary
        class="focus-visible:ring-ring/50 flex min-h-11 cursor-pointer list-none items-center gap-2 rounded-lg px-4 py-2 text-sm font-medium outline-none focus-visible:ring-[3px] [&::-webkit-details-marker]:hidden"
      >
        <FoldChevron />
        File details
      </summary>
      <dl class="grid grid-cols-2 gap-x-6 gap-y-3 border-t px-4 py-3 text-sm">
        <div>
          <dt class="text-muted-foreground text-xs">Format</dt>
          <dd>{FORMAT_LABELS[data.format]}</dd>
        </div>
        {#if data.account.iban && prefs.iban(data.account.iban)}
          <div class="min-w-0">
            <dt class="text-muted-foreground text-xs">Account IBAN</dt>
            <dd class="break-words">{prefs.iban(data.account.iban)}</dd>
          </div>
        {/if}
        {#each [{ label: "Opening balance", balance: data.statement?.openingBalance }, { label: "Closing balance", balance: data.statement?.closingBalance }] as item (item.label)}
          <div>
            <dt class="text-muted-foreground text-xs">{item.label}</dt>
            <dd>
              {#if item.balance}
                <Amount
                  value={item.balance.amount}
                  currency={item.balance.currency}
                />
                <span class="text-muted-foreground block text-xs">
                  {prefs.date(item.balance.date)}
                </span>
              {:else}
                <span class="text-muted-foreground">Not in the file</span>
              {/if}
            </dd>
          </div>
        {/each}
      </dl>
    </details>
  {/if}

  <div
    class="bg-background/95 sticky bottom-(--bottom-bar-offset) z-10 -mx-4 grid gap-2 border-t px-4 py-3 backdrop-blur md:-mx-8 md:px-8 md:pb-[max(0.75rem,env(safe-area-inset-bottom))]"
  >
    <FormAlert
      message={formError(confirmErrors) ??
        formError(cancelErrors) ??
        formError(moveErrors)}
    />
    {#if data.matchingAccount}
      <p class="text-sm break-words">
        This statement is for <span class="font-medium">
          {data.matchingAccount.name}
        </span>.
      </p>
    {/if}
    <div
      class={cn(
        "flex flex-wrap items-center gap-3",
        data.matchingAccount && "max-sm:flex-col-reverse max-sm:items-stretch",
      )}
    >
      <form
        method="POST"
        action="?/cancel"
        class={cn(
          (nothingNew || deadEnd) && !data.matchingAccount
            ? "ms-auto"
            : "me-auto",
          data.matchingAccount && "max-sm:me-0",
        )}
        use:enhance={submitHandler({
          setPending: (v) => (cancelling = v),
          setErrors: (e) => (cancelErrors = e),
        })}
      >
        <Button
          type="submit"
          class={barButton}
          variant={(nothingNew || deadEnd) && !data.matchingAccount
            ? "default"
            : "outline"}
          disabled={busy}
        >
          {#if cancelling}
            <Spinner />Closing…
          {:else if nothingNew}
            Done
          {:else if deadEnd}
            Choose another file
          {:else}
            Cancel
          {/if}
        </Button>
      </form>
      {#if data.canConfirm && !nothingNew}
        <form
          method="POST"
          action="?/confirm"
          use:enhance={submitHandler({
            setPending: (v) => (confirming = v),
            setErrors: (e) => {
              confirmErrors = e;
              // The preview on screen may be what was refused, so show the current one.
              if (Object.keys(e).length > 0) void refreshAll();
            },
            knownFields: [],
          })}
        >
          {#each separate as id (id)}
            <input type="hidden" name="separate" value={id} />
          {/each}
          <input type="hidden" name="accountId" value={data.account.id} />
          <Button
            type="submit"
            class={barButton}
            variant={data.matchingAccount ? "outline" : "default"}
            disabled={busy}
          >
            {#if confirming}
              <Spinner />Importing…
            {:else if data.matchingAccount}
              Import into {data.account.name} anyway
            {:else}
              Import {plural(data.counts.new, "payment")}
            {/if}
          </Button>
        </form>
      {/if}
      {#if data.matchingAccount}
        <form
          method="POST"
          action="?/changeAccount"
          use:enhance={submitHandler({
            setPending: (v) => (moving = v),
            setErrors: (e) => (moveErrors = e),
            knownFields: [],
          })}
        >
          <input
            type="hidden"
            name="accountId"
            value={data.matchingAccount.id}
          />
          <Button type="submit" class={barButton} disabled={busy}>
            {#if moving}
              <Spinner />Moving…
            {:else}
              Import into {data.matchingAccount.name}
            {/if}
          </Button>
        </form>
      {:else if fixColumns}
        <Button href={mappingHref} class="h-10">
          {data.needsMapping ? "Set up columns" : "Check column setup"}
        </Button>
      {/if}
    </div>
  </div>
</div>
