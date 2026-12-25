<script lang="ts">
  import { enhance } from "$app/forms";
  import { resolve } from "$app/paths";
  import { navigating, page } from "$app/state";
  import { onDestroy, tick } from "svelte";
  import type { SubmitFunction } from "$app/forms";
  import ArrowLeftIcon from "@lucide/svelte/icons/arrow-left";
  import SearchIcon from "@lucide/svelte/icons/search";
  import Amount from "$lib/components/Amount.svelte";
  import FormField from "$lib/components/FormField.svelte";
  import { Badge } from "$lib/components/ui/badge";
  import { Button } from "$lib/components/ui/button";
  import { Input } from "$lib/components/ui/input";
  import * as InputGroup from "$lib/components/ui/input-group";
  import { Spinner } from "$lib/components/ui/spinner";
  import { minorToSignedInput } from "$lib/amount-input";
  import type { FormErrors } from "$lib/form-errors";
  import { submitHandler } from "$lib/form-submit";
  import { minor } from "$lib/money";
  import type {
    CandidatePage,
    CandidateTransaction,
  } from "$lib/server/bills/candidates";
  import { usePreferences } from "$lib/preferences.svelte";

  const prefs = usePreferences();

  let {
    currency,
    candidates,
    query,
    pageHref,
    onLinked,
  }: {
    currency: string;
    candidates: CandidatePage;
    query: string;
    pageHref: (page: number) => string;
    onLinked: () => void;
  } = $props();

  const uid = $props.id();
  let picked = $state<CandidateTransaction | null>(null);
  let pending = $state(false);
  let errors = $state<NonNullable<FormErrors>>({});
  // svelte-ignore state_referenced_locally
  let search = $state(query);
  let searchForm = $state<HTMLFormElement>();
  let timer: ReturnType<typeof setTimeout> | undefined;
  onDestroy(() => clearTimeout(timer));

  const loading = $derived(navigating.to?.url.pathname === page.url.pathname);
  const refund = $derived((picked?.suggestedAmount ?? 0) < 0);
  const messages = $derived([
    ...(errors.amount ?? []),
    ...(errors.transactionId ?? []),
    ...(errors.form ?? []),
  ]);

  const submit = submitHandler({
    setPending: (v) => (pending = v),
    setErrors: (e) => (errors = e),
    knownFields: ["amount", "transactionId"],
    successMessage: "Payment linked",
  });
  const link: SubmitFunction = (input) => {
    const prepared = submit(input);
    return async (event) => {
      const finish = await prepared;
      await finish?.(event);
      if (event.result.type === "success") onLinked();
    };
  };

  function searchSoon() {
    clearTimeout(timer);
    timer = setTimeout(() => searchForm?.requestSubmit(), 300);
  }

  let root = $state<HTMLDivElement>();

  /** The pressed button goes away with its step, so focus stays on the content. */
  async function show(candidate: CandidateTransaction | null) {
    errors = {};
    picked = candidate;
    await tick();
    root?.focus();
  }

  const title = (c: CandidateTransaction) =>
    c.counterpartyName ?? c.description ?? "Payment";

  const partlyUsed = (c: CandidateTransaction) =>
    Math.abs(c.unallocated) !== Math.abs(c.amount);
</script>

{#snippet summary(c: CandidateTransaction)}
  <span class="grid min-w-0 flex-1 gap-0.5 text-start">
    <span class="truncate text-sm font-medium">{title(c)}</span>
    {#if c.counterpartyName && c.description}
      <span class="text-muted-foreground truncate text-xs">
        {c.description}
      </span>
    {/if}
    <span class="text-muted-foreground truncate text-xs">
      {prefs.date(c.bookingDate)} · {c.accountName}
    </span>
    {#if c.sameAmount || c.sameCreditor}
      <span class="flex flex-wrap gap-1">
        {#if c.sameAmount}
          <Badge variant="outline" class="text-muted-foreground">
            Same amount
          </Badge>
        {/if}
        {#if c.sameCreditor}
          <Badge variant="outline" class="text-muted-foreground">
            Same creditor
          </Badge>
        {/if}
      </span>
    {/if}
  </span>
  <span class="grid shrink-0 justify-items-end gap-0.5">
    <Amount
      value={c.amount}
      currency={c.currency}
      flow
      class="text-sm font-semibold"
    />
    {#if partlyUsed(c)}
      <span class="text-muted-foreground text-xs">
        <Amount
          value={minor(Math.abs(c.unallocated))}
          currency={c.currency}
          class="text-xs"
        /> not linked yet
      </span>
    {/if}
  </span>
{/snippet}

<div
  bind:this={root}
  tabindex="-1"
  class="flex min-h-0 min-w-0 flex-col outline-none"
>
  {#if picked}
    <div class="grid min-w-0 gap-4">
      <Button
        type="button"
        variant="ghost"
        size="sm"
        class="-ms-2 w-fit"
        disabled={pending}
        onclick={() => show(null)}
      >
        <ArrowLeftIcon /> Choose another payment
      </Button>
      <div class="bg-muted/40 flex items-start gap-3 rounded-lg border p-3">
        {@render summary(picked)}
      </div>
      <form
        method="POST"
        action="?/allocate"
        class="grid gap-4"
        use:enhance={link}
      >
        <input type="hidden" name="transactionId" value={picked.id} />
        <FormField
          label={refund
            ? `Refund amount (${currency})`
            : `Amount for this bill (${currency})`}
          for="{uid}-amount"
          hint={refund
            ? "Keep the minus sign: it records money coming back."
            : "Change it if only part of the payment was for this bill."}
        >
          <Input
            id="{uid}-amount"
            name="amount"
            inputmode="decimal"
            autocomplete="off"
            class="text-end tabular-nums"
            value={minorToSignedInput(picked.suggestedAmount, currency)}
            aria-invalid={messages.length > 0}
          />
        </FormField>
        {#if messages.length}
          <p class="text-destructive text-sm" role="alert">
            {messages.join(" ")}
          </p>
        {/if}
        <Button type="submit" disabled={pending} class="sm:justify-self-end">
          {#if pending}<Spinner />{/if}
          Link payment
        </Button>
      </form>
    </div>
  {:else}
    <div class="flex min-h-0 min-w-0 flex-col gap-3">
      <form
        bind:this={searchForm}
        method="GET"
        role="search"
        data-sveltekit-reset="false"
        data-sveltekit-replacestate
        onsubmit={() => clearTimeout(timer)}
      >
        <InputGroup.Root>
          <InputGroup.Addon>
            {#if loading}<Spinner />{:else}<SearchIcon />{/if}
          </InputGroup.Addon>
          <InputGroup.Input
            name="q"
            type="search"
            bind:value={search}
            oninput={searchSoon}
            placeholder="Name, reference or amount"
            aria-label="Search payments"
            autocomplete="off"
          />
        </InputGroup.Root>
      </form>

      {#if candidates.items.length > 0}
        {#key `${candidates.page}|${query}`}
          <ul class="min-h-0 divide-y overflow-y-auto rounded-lg border">
            {#each candidates.items as candidate (candidate.id)}
              <li>
                <button
                  type="button"
                  class="hover:bg-muted/60 focus-visible:ring-ring/50 flex w-full items-start gap-3 p-3 outline-none focus-visible:ring-[3px] focus-visible:ring-inset"
                  onclick={() => show(candidate)}
                >
                  {@render summary(candidate)}
                </button>
              </li>
            {/each}
          </ul>
        {/key}
      {:else}
        <p
          class="text-muted-foreground rounded-lg border border-dashed p-4 text-sm"
        >
          {#if query}
            No payment matches "{query}".
          {:else}
            No {currency} payment left to link.
            <a class="underline" href={resolve("/(app)/import")}>
              Import statement
            </a>
          {/if}
        </p>
      {/if}

      {#if candidates.pageCount > 1}
        <nav
          class="flex shrink-0 items-center justify-between gap-2 text-sm"
          aria-label="Pages of payments"
        >
          <Button
            variant="outline"
            size="sm"
            href={pageHref(candidates.page - 1)}
            disabled={candidates.page <= 1}
            data-sveltekit-reset={false}
            data-sveltekit-replacestate
          >
            Previous
          </Button>
          <span class="text-muted-foreground tabular-nums">
            Page {candidates.page} of {candidates.pageCount}
          </span>
          <Button
            variant="outline"
            size="sm"
            href={pageHref(candidates.page + 1)}
            disabled={candidates.page >= candidates.pageCount}
            data-sveltekit-reset={false}
            data-sveltekit-replacestate
          >
            Next
          </Button>
        </nav>
      {/if}
    </div>
  {/if}
</div>
