<script lang="ts">
  import { afterNavigate, beforeNavigate, goto } from "$app/navigation";
  import { resolve } from "$app/paths";
  import { navigating, page } from "$app/state";
  import { onDestroy, untrack } from "svelte";
  import SearchIcon from "@lucide/svelte/icons/search";
  import WalletIcon from "@lucide/svelte/icons/wallet";
  import PageHeader from "$lib/components/app/page-header.svelte";
  import BillRow from "$lib/components/bills/BillRow.svelte";
  import InstitutionLogo from "$lib/components/InstitutionLogo.svelte";
  import * as Empty from "$lib/components/ui/empty";
  import { Input } from "$lib/components/ui/input";
  import { Spinner } from "$lib/components/ui/spinner";
  import { ACCOUNT_TYPE_LABELS } from "$lib/account-types";
  import { usePreferences } from "$lib/preferences.svelte";
  import PaymentList from "../payments/PaymentList.svelte";
  import { toPaymentRow } from "../payments/payment-rows";
  import type { PageProps } from "./$types";

  const prefs = usePreferences();

  let { data }: PageProps = $props();

  let search = $state(untrack(() => data.q));
  // The query this box last asked for: its own results must not overwrite what is typed since.
  let sent = untrack(() => data.q);
  let timer: ReturnType<typeof setTimeout> | undefined;

  onDestroy(() => clearTimeout(timer));
  // A pending search must not cancel a link that was just followed.
  beforeNavigate(() => clearTimeout(timer));
  afterNavigate(() => {
    const q = page.url.searchParams.get("q") ?? "";
    if (q !== sent) search = sent = q;
  });

  function searchSoon() {
    clearTimeout(timer);
    timer = setTimeout(() => {
      sent = search;
      const params = search === "" ? "" : `?q=${encodeURIComponent(search)}`;
      // A newer navigation replaces an older one, so results cannot arrive out of order.
      // eslint-disable-next-line svelte/no-navigation-without-resolve
      void goto(`${resolve("/(app)/search")}${params}`, {
        replace: true,
        reset: false,
      });
    }, 250);
  }

  const loading = $derived(navigating.to?.url.pathname === page.url.pathname);
  const searched = $derived(data.q !== "" && !data.tooShort);
  const total = $derived(
    data.accounts.total + data.bills.total + data.payments.total,
  );
  const announcement = $derived(
    searched ? `${total} ${total === 1 ? "result" : "results"}` : "",
  );

  const rows = $derived(
    data.payments.items.map((tx) =>
      toPaymentRow(tx, {
        categories: data.categories,
        currency: tx.currency,
        accountName: tx.accountName,
        search: data.q,
        displayIban: (iban) => prefs.iban(iban),
        href: `${resolve("/(app)/accounts/[id]", { id: tx.accountId })}?tx=${tx.id}`,
      }),
    ),
  );

  const allPaymentsHref = $derived(
    data.payments.all &&
      `${resolve("/(app)/payments")}?${new URLSearchParams(data.payments.all)}`,
  );
  const allBillsHref = $derived(
    data.bills.inList
      ? `${resolve("/(app)/bills")}?${new URLSearchParams({ q: data.q })}`
      : null,
  );

  const linkClass =
    "text-primary focus-visible:ring-ring/50 w-fit rounded-md py-1 text-sm font-medium underline-offset-4 outline-none hover:underline focus-visible:ring-[3px]";
</script>

<svelte:head>
  <title>Search · Kept</title>
</svelte:head>

{#snippet more(shown: number, all: number, what: string, href: string | null)}
  {#if all > shown}
    {#if href}
      <!-- eslint-disable svelte/no-navigation-without-resolve -->
      <a {href} class={linkClass}>Show all {all} {what}</a>
      <!-- eslint-enable svelte/no-navigation-without-resolve -->
    {:else}
      <p class="text-muted-foreground text-sm">
        Showing {shown} of {all}
        {what}. Type more to narrow them down.
      </p>
    {/if}
  {/if}
{/snippet}

<div class="grid grid-cols-[minmax(0,1fr)] gap-6">
  <PageHeader title="Search" />

  <form
    method="GET"
    role="search"
    class="relative"
    data-sveltekit-reset="false"
    data-sveltekit-replacestate
    onsubmit={() => {
      clearTimeout(timer);
      sent = search;
    }}
  >
    <span
      class="text-muted-foreground pointer-events-none absolute start-3 top-1/2 flex -translate-y-1/2"
    >
      {#if loading}
        <Spinner />
      {:else}
        <SearchIcon class="size-4" aria-hidden="true" />
      {/if}
    </span>
    <Input
      name="q"
      type="search"
      aria-label="Search payments, bills and accounts"
      placeholder="Search"
      autocomplete="off"
      autofocus
      maxlength={200}
      class="h-11 ps-9"
      bind:value={search}
      oninput={searchSoon}
    />
  </form>

  <p class="sr-only" aria-live="polite">{announcement}</p>

  {#if !searched}
    <p class="text-muted-foreground text-sm">
      {data.tooShort
        ? "Type at least 2 characters."
        : "Find payments, bills and accounts by name, text, amount, reference or IBAN."}
    </p>
  {:else if total === 0}
    <Empty.Root class="border border-dashed">
      <Empty.Header>
        <Empty.Media variant="icon"><SearchIcon /></Empty.Media>
        <Empty.Title class="max-w-full break-all">
          Nothing found for “{data.q}”
        </Empty.Title>
      </Empty.Header>
    </Empty.Root>
  {:else}
    {#if data.accounts.total > 0}
      <section class="grid gap-2" aria-labelledby="accounts-heading">
        <h2 id="accounts-heading" class="font-medium">Accounts</h2>
        <ul class="divide-y overflow-hidden rounded-lg border">
          {#each data.accounts.items as account (account.id)}
            <li>
              <a
                href={resolve("/(app)/accounts/[id]", { id: account.id })}
                class="hover:bg-muted/50 focus-visible:ring-ring/50 flex items-center gap-3 px-3 py-2.5 outline-none focus-visible:ring-[3px] focus-visible:ring-inset"
              >
                {#if account.institution}
                  <InstitutionLogo institution={account.institution} />
                {:else}
                  <span
                    class="bg-muted text-muted-foreground flex size-8 shrink-0 items-center justify-center rounded-full"
                    aria-hidden="true"
                  >
                    <WalletIcon class="size-4" />
                  </span>
                {/if}
                <span class="grid min-w-0">
                  <span class="truncate text-sm font-medium">
                    {account.name}{account.archived ? " (archived)" : ""}
                  </span>
                  <span class="text-muted-foreground truncate text-xs">
                    {[
                      account.institution?.name,
                      ACCOUNT_TYPE_LABELS[account.type],
                      account.currency,
                      account.iban ? prefs.iban(account.iban) : null,
                    ]
                      .filter(Boolean)
                      .join(" · ")}
                  </span>
                </span>
              </a>
            </li>
          {/each}
        </ul>
        {@render more(
          data.accounts.items.length,
          data.accounts.total,
          "accounts",
          null,
        )}
      </section>
    {/if}

    {#if data.bills.total > 0}
      <section class="grid gap-2" aria-labelledby="bills-heading">
        <h2 id="bills-heading" class="font-medium">Bills</h2>
        <ul class="divide-y overflow-hidden rounded-lg border">
          {#each data.bills.items as bill (bill.id)}
            <BillRow {bill} />
          {/each}
        </ul>
        {@render more(
          data.bills.items.length,
          data.bills.total,
          "bills",
          allBillsHref,
        )}
      </section>
    {/if}

    {#if data.payments.total > 0}
      <section class="grid gap-2" aria-labelledby="payments-heading">
        <h2 id="payments-heading" class="font-medium">Payments</h2>
        <PaymentList
          {rows}
          groupByDay={false}
          linkState={{ fromPayments: true }}
        />
        {@render more(
          data.payments.items.length,
          data.payments.total,
          "payments",
          allPaymentsHref,
        )}
      </section>
    {/if}
  {/if}
</div>
