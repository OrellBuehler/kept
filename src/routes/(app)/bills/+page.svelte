<script lang="ts">
  import PageHeader from "$lib/components/app/page-header.svelte";
  import { resolve } from "$app/paths";
  import { enhance } from "$app/forms";
  import { afterNavigate, goto } from "$app/navigation";
  import { navigating, page } from "$app/state";
  import { onDestroy } from "svelte";
  import { toast } from "svelte-sonner";
  import { Spinner } from "$lib/components/ui/spinner";
  import type { FormErrors } from "$lib/form-errors";
  import { submitHandler } from "$lib/form-submit";
  import { SvelteURLSearchParams } from "svelte/reactivity";
  import BanknoteIcon from "@lucide/svelte/icons/banknote";
  import PlusIcon from "@lucide/svelte/icons/plus";
  import ReceiptIcon from "@lucide/svelte/icons/receipt";
  import SearchIcon from "@lucide/svelte/icons/search";
  import CircleCheckIcon from "@lucide/svelte/icons/circle-check";
  import TriangleAlertIcon from "@lucide/svelte/icons/triangle-alert";
  import * as Alert from "$lib/components/ui/alert";
  import * as InputGroup from "$lib/components/ui/input-group";
  import * as NativeSelect from "$lib/components/ui/native-select";
  import * as Empty from "$lib/components/ui/empty";
  import * as Tabs from "$lib/components/ui/tabs";
  import { Button } from "$lib/components/ui/button";
  import BillRow from "$lib/components/bills/BillRow.svelte";
  import SuggestionCard from "$lib/components/bills/SuggestionCard.svelte";
  import type { PageProps } from "./$types";

  let { data }: PageProps = $props();

  let matching = $state(false);
  let matchErrors = $state<NonNullable<FormErrors>>({});

  // One card per payment, listing every bill it could have paid.
  const suggestionGroups = $derived.by(() => {
    const groups: (typeof data.suggestions)[] = [];
    const byPayment: Record<string, typeof data.suggestions> = {};
    for (const s of data.suggestions) {
      const group = byPayment[s.transactionId];
      if (group) group.push(s);
      else groups.push((byPayment[s.transactionId] = [s]));
    }
    return groups;
  });

  const toPay = $derived([
    ...data.groups.overdue,
    ...data.groups.dueSoon,
    ...data.openLater,
  ]);
  const suggested = $derived(new Set(data.suggestions.map((s) => s.billId)));

  const statusOptions = [
    { value: "all", label: "All" },
    { value: "open", label: "Still to pay" },
    { value: "overdue", label: "Overdue" },
    { value: "paid", label: "Paid" },
    { value: "refund", label: "Waiting for refund" },
    { value: "cancelled", label: "Cancelled" },
  ];

  const view = $derived(
    ["q", "status", "page"].some((key) => page.url.searchParams.has(key))
      ? "all"
      : "pay",
  );
  const allHref = resolve("/(app)/bills?status=all");

  let suggestionList = $state<HTMLUListElement>();
  let toPayTab = $state<HTMLButtonElement | null>(null);

  function focusNextAnswer() {
    (
      suggestionList?.querySelector<HTMLElement>('button[type="submit"]') ??
      toPayTab
    )?.focus();
  }

  function show(next: string) {
    if (next === view) return;
    const target = resolve(
      next === "all" ? "/(app)/bills?status=all" : "/(app)/bills",
    );
    void goto(target, { replace: true, reset: false });
  }

  // svelte-ignore state_referenced_locally
  let search = $state(data.query.q);
  let searchForm = $state<HTMLFormElement>();
  let timer: ReturnType<typeof setTimeout> | undefined;
  onDestroy(() => clearTimeout(timer));
  // The box keeps what is being typed; any other navigation sets it from the address.
  afterNavigate(({ type }) => {
    if (type !== "form") search = data.query.q;
  });

  function searchSoon() {
    clearTimeout(timer);
    timer = setTimeout(() => searchForm?.requestSubmit(), 300);
  }

  const loading = $derived(navigating.to?.url.pathname === page.url.pathname);
  const filtered = $derived(data.query.q !== "" || data.query.status !== "all");
  const first = $derived(
    data.list.total === 0 ? 0 : (data.list.page - 1) * data.list.pageSize + 1,
  );
  const last = $derived(
    Math.min(data.list.total, data.list.page * data.list.pageSize),
  );

  function pageHref(n: number) {
    const params = new SvelteURLSearchParams(page.url.search);
    params.set("status", data.query.status);
    if (n <= 1) params.delete("page");
    else params.set("page", String(n));
    return `?${params.toString()}`;
  }
</script>

<svelte:head>
  <title>Bills · Kept</title>
</svelte:head>

<div class="grid grid-cols-[minmax(0,1fr)] gap-6">
  <PageHeader title="Bills">
    {#snippet actions()}
      {#if toPay.some((b) => b.kind === "invoice")}
        <Button variant="outline" href={resolve("/(app)/bills/pay")}>
          <BanknoteIcon /> Pay bills
        </Button>
      {/if}
      {#if data.counts.total > 0}
        <Button href={resolve("/(app)/bills/new")}>
          <PlusIcon /> Add bill
        </Button>
      {/if}
    {/snippet}
  </PageHeader>

  {#if data.autoMatchPending > 0}
    <Alert.Root>
      <CircleCheckIcon />
      <Alert.Description class="flex flex-wrap items-center gap-3">
        <span>
          {data.autoMatchPending}
          {data.autoMatchPending === 1 ? "payment fits" : "payments fit"} a bill exactly.
        </span>
        <form
          method="POST"
          action="?/matchNow"
          use:enhance={submitHandler({
            setPending: (v) => (matching = v),
            setErrors: (e) => (matchErrors = e),
            onSuccessData: (d) => {
              const n = typeof d?.matched === "number" ? d.matched : 0;
              toast.success(`${n} ${n === 1 ? "payment" : "payments"} linked.`);
            },
          })}
        >
          <Button type="submit" variant="secondary" disabled={matching}>
            {#if matching}<Spinner />{/if}
            Link now
          </Button>
        </form>
      </Alert.Description>
    </Alert.Root>
    {#each Object.values(matchErrors).flat() as message (message)}
      <p class="text-destructive text-sm" role="alert">{message}</p>
    {/each}
  {/if}

  {#if data.matchingFailed}
    <Alert.Root variant="destructive">
      <TriangleAlertIcon />
      <Alert.Description>
        Kept could not look for payments to link. Reload the page to try again.
      </Alert.Description>
    </Alert.Root>
  {/if}

  {#if data.counts.total === 0}
    <Empty.Root class="border border-dashed">
      <Empty.Header>
        <Empty.Media variant="icon"><ReceiptIcon /></Empty.Media>
        <Empty.Title>No bills yet</Empty.Title>
        <Empty.Description>
          Upload a bill as a PDF or add it by hand. Kept shows what is due and
          finds the payment for you.
        </Empty.Description>
      </Empty.Header>
      <Empty.Content>
        <Button href={resolve("/(app)/bills/new")}>
          <PlusIcon /> Add bill
        </Button>
      </Empty.Content>
    </Empty.Root>
  {:else}
    <Tabs.Root value={view} onValueChange={show}>
      <Tabs.List>
        <Tabs.Trigger bind:ref={toPayTab} value="pay" class="px-3 tabular-nums">
          To pay ({toPay.length})
        </Tabs.Trigger>
        <Tabs.Trigger value="all" class="px-3 tabular-nums">
          All bills ({data.counts.total})
        </Tabs.Trigger>
      </Tabs.List>

      <Tabs.Content
        value="pay"
        class="grid grid-cols-[minmax(0,1fr)] gap-6 pt-2"
      >
        {#if toPay.length > 0}
          <ul class="divide-y overflow-hidden rounded-lg border">
            {#each toPay as bill (bill.id)}
              <BillRow
                {bill}
                note={suggested.has(bill.id) ? "Payment found" : undefined}
              />
            {/each}
          </ul>
        {:else}
          <p
            class="text-muted-foreground flex items-center gap-2 rounded-lg border border-dashed p-4 text-sm"
          >
            <CircleCheckIcon
              class="size-4 shrink-0 text-emerald-600 dark:text-emerald-400"
              aria-hidden="true"
            />
            Nothing to pay right now.
          </p>
        {/if}

        {#if suggestionGroups.length > 0}
          <section class="grid gap-2" aria-labelledby="suggestions-heading">
            <h2 id="suggestions-heading" class="font-medium">
              Did these payments pay your bills?
            </h2>
            <ul bind:this={suggestionList} class="divide-y rounded-lg border">
              {#each suggestionGroups as group (group[0]?.transactionId)}
                <SuggestionCard
                  suggestions={group}
                  confirmVariant="secondary"
                  confirmAction="?/confirmSuggestion"
                  dismissAction="?/dismissSuggestion"
                  onAnswered={focusNextAnswer}
                />
              {/each}
            </ul>
          </section>
        {/if}

        {#if data.suggestionsTruncated && !data.matchingFailed}
          <p class="text-muted-foreground text-xs">
            Only recent payments were checked. Older ones can be linked from the
            bill.
          </p>
        {/if}

        {#if data.groups.awaitingRefund.length > 0}
          <section class="grid gap-2" aria-labelledby="refund-heading">
            <h2 id="refund-heading" class="font-medium">
              Money you are waiting for
            </h2>
            <ul class="divide-y overflow-hidden rounded-lg border">
              {#each data.groups.awaitingRefund as bill (bill.id)}
                <BillRow {bill} />
              {/each}
            </ul>
          </section>
        {/if}
      </Tabs.Content>

      <Tabs.Content
        value="all"
        class="grid grid-cols-[minmax(0,1fr)] gap-3 pt-2"
      >
        <form
          bind:this={searchForm}
          method="GET"
          role="search"
          class="flex flex-wrap items-center gap-2"
          data-sveltekit-reset="false"
          data-sveltekit-replacestate
          onsubmit={() => clearTimeout(timer)}
        >
          <InputGroup.Root class="min-w-0 flex-1 basis-56">
            <InputGroup.Addon>
              {#if loading}<Spinner />{:else}<SearchIcon />{/if}
            </InputGroup.Addon>
            <InputGroup.Input
              name="q"
              type="search"
              aria-label="Search bills"
              placeholder="Name, number or amount"
              autocomplete="off"
              bind:value={search}
              oninput={searchSoon}
            />
          </InputGroup.Root>
          <NativeSelect.Root
            name="status"
            aria-label="Status"
            value={data.query.status}
            onchange={(e) => e.currentTarget.form?.requestSubmit()}
          >
            {#each statusOptions as option (option.value)}
              <NativeSelect.Option value={option.value}>
                {option.label}
              </NativeSelect.Option>
            {/each}
          </NativeSelect.Root>
          {#if filtered}
            <Button
              variant="ghost"
              href={allHref}
              onclick={() => (search = "")}
            >
              Clear
            </Button>
          {/if}
        </form>

        {#if data.list.total === 0}
          <Empty.Root class="border border-dashed">
            <Empty.Header>
              <Empty.Media variant="icon"><ReceiptIcon /></Empty.Media>
              <Empty.Title>No bills match</Empty.Title>
              <Empty.Description>
                Try other words or another status.
              </Empty.Description>
            </Empty.Header>
          </Empty.Root>
        {:else}
          <ul class="divide-y overflow-hidden rounded-lg border">
            {#each data.list.items as bill (bill.id)}
              <BillRow {bill} />
            {/each}
          </ul>

          {#if data.list.pageCount > 1}
            <nav
              class="flex flex-wrap items-center justify-between gap-2"
              aria-label="Pagination"
            >
              <p class="text-muted-foreground text-sm tabular-nums">
                {first}–{last} of {data.list.total}
              </p>
              <div class="flex items-center gap-2">
                <Button
                  variant="outline"
                  size="sm"
                  href={pageHref(data.list.page - 1)}
                  disabled={data.list.page <= 1}
                >
                  Previous
                </Button>
                <Button
                  variant="outline"
                  size="sm"
                  href={pageHref(data.list.page + 1)}
                  disabled={data.list.page >= data.list.pageCount}
                >
                  Next
                </Button>
              </div>
            </nav>
          {/if}
        {/if}
      </Tabs.Content>
    </Tabs.Root>
  {/if}
</div>
