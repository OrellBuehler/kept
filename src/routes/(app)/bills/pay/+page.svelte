<script lang="ts">
  import { tick, untrack } from "svelte";
  import { SvelteSet } from "svelte/reactivity";
  import { enhance, type SubmitFunction } from "$app/forms";
  import { resolve } from "$app/paths";
  import { refreshAll } from "$app/navigation";
  import { toast } from "svelte-sonner";
  import CircleAlertIcon from "@lucide/svelte/icons/circle-alert";
  import CircleCheckIcon from "@lucide/svelte/icons/circle-check";
  import DownloadIcon from "@lucide/svelte/icons/download";
  import FileClockIcon from "@lucide/svelte/icons/file-clock";
  import LandmarkIcon from "@lucide/svelte/icons/landmark";
  import ReceiptIcon from "@lucide/svelte/icons/receipt";
  import Amount from "$lib/components/Amount.svelte";
  import ConfirmActionDialog from "$lib/components/ConfirmActionDialog.svelte";
  import FormField from "$lib/components/FormField.svelte";
  import Disclosure from "$lib/components/app/disclosure.svelte";
  import LocalTime from "$lib/components/app/local-time.svelte";
  import PageHeader from "$lib/components/app/page-header.svelte";
  import * as Alert from "$lib/components/ui/alert";
  import * as AlertDialog from "$lib/components/ui/alert-dialog";
  import { Button } from "$lib/components/ui/button";
  import { Checkbox } from "$lib/components/ui/checkbox";
  import * as Empty from "$lib/components/ui/empty";
  import { Input } from "$lib/components/ui/input";
  import { Label } from "$lib/components/ui/label";
  import * as NativeSelect from "$lib/components/ui/native-select";
  import * as RadioGroup from "$lib/components/ui/radio-group";
  import { Spinner } from "$lib/components/ui/spinner";
  import { submitHandler } from "$lib/form-submit";
  import { usePreferences } from "$lib/preferences.svelte";
  import type { PayableBill } from "$lib/server/payment-files/payment-files";
  import AddressForm from "./AddressForm.svelte";
  import {
    addDays,
    convertedCurrencies,
    fileName,
    groupBills,
    initialSelection,
    nextWorkingDay,
    readableAddresses,
    tickedByDefault,
    totals,
    weekendMove,
  } from "./selection";
  import type { PageProps } from "./$types";

  const DOWNLOAD_FAILED =
    "The download failed. Look under Recent files before you try again: the file may have been created.";

  const uid = $props.id();
  const prefs = usePreferences();

  let { data }: PageProps = $props();

  const selected = new SvelteSet(
    untrack(() => initialSelection(data.bills, data.preselected, data.today)),
  );
  const groups = $derived(groupBills(data.bills));
  const chosen = $derived(groups.payable.filter((b) => selected.has(b.id)));
  const sums = $derived(totals(chosen));
  const filed = $derived(chosen.filter((b) => b.lastFile !== null).length);
  const seemPaid = $derived(chosen.filter((b) => b.maybePaid).length);
  const readable = $derived(readableAddresses(data.bills));
  const lacksAddress = $derived(
    groups.blocked.some((b) => b.problems.some((p) => p.code === "no_address")),
  );

  let accountId = $state(untrack(() => data.defaultAccountId ?? ""));
  const account = $derived(
    data.accounts.find((a) => a.id === accountId) ?? data.accounts[0],
  );
  const converted = $derived(
    account ? convertedCurrencies(chosen, account.currency) : [],
  );
  let when = $state("due");
  let date = $state(untrack(() => nextWorkingDay(data.today)));
  const monday = $derived(when === "date" ? weekendMove(date) : null);
  let debtorName = $state(untrack(() => data.debtorName));

  let pending = $state(false);
  let error = $state("");
  let downloaded = $state(false);
  let confirmOpen = $state(false);
  let filling = $state(false);
  let fillError = $state("");
  let editing = $state<string | null>(null);
  let discardId = $state("");
  let discardOpen = $state(false);

  let billsHeading = $state<HTMLHeadingElement>();
  let needsHeading = $state<HTMLHeadingElement>();
  let success = $state<HTMLDivElement>();
  let filesSection = $state<HTMLElement>();

  const rowId = (id: string) => `${uid}-bill-${id}`;
  const name = (bill: PayableBill) => bill.creditorName ?? "Unnamed bill";
  const billHref = (id: string) => resolve("/(app)/bills/[id]", { id });

  const localDay = (ms: number) => {
    const d = new Date(ms);
    const two = (n: number) => String(n).padStart(2, "0");
    return `${d.getFullYear()}-${two(d.getMonth() + 1)}-${two(d.getDate())}`;
  };

  function due(bill: PayableBill) {
    if (bill.dueDate === null) return "No due date";
    return bill.overdue
      ? `Overdue since ${prefs.date(bill.dueDate)}`
      : `Due ${prefs.date(bill.dueDate)}`;
  }

  function setTicked(id: string, on: boolean) {
    error = "";
    if (on) selected.add(id);
    else selected.delete(id);
  }

  function selectAll(on: boolean) {
    for (const bill of groups.payable) setTicked(bill.id, on);
  }

  function addressSaved(id: string) {
    editing = null;
    const bill = data.bills.find((b) => b.id === id);
    // A bill that may be paid already is never ticked for the user.
    if (bill && !bill.maybePaid && bill.lastFile === null) selected.add(id);
    const box = document.getElementById(rowId(id));
    (box ?? needsHeading ?? billsHeading)?.focus();
  }

  async function closeAddress(id: string) {
    editing = null;
    await tick();
    document.getElementById(`${uid}-add-${id}`)?.focus();
  }

  const addresses = (n: number) => `${n} ${n === 1 ? "address" : "addresses"}`;

  const fill: SubmitFunction = (input) => {
    const asked = [...readable];
    const handle = submitHandler({
      setPending: (v) => (filling = v),
      setErrors: (e) => (fillError = Object.values(e).flat().join(" ")),
      knownFields: [],
      onSuccessData: (d) => {
        const filled = Number(d?.filled ?? 0);
        const missing = Number(d?.notFound ?? 0);
        if (filled > 0) toast.success(`${addresses(filled)} added`);
        if (missing > 0) {
          toast.warning(`${addresses(missing)} could not be read`);
        }
      },
    })(input);
    return async (options) => {
      if (typeof handle !== "function") return;
      await handle(options);
      if (options.result.type !== "success") return;
      await tick();
      for (const bill of data.bills) {
        if (asked.includes(bill.id) && tickedByDefault(bill, data.today)) {
          selected.add(bill.id);
        }
      }
      billsHeading?.focus();
    };
  };

  function ask(event: SubmitEvent) {
    event.preventDefault();
    if (pending || chosen.length === 0) return;
    if (filed > 0) confirmOpen = true;
    else void download();
  }

  async function download() {
    if (pending) return;
    confirmOpen = false;
    pending = true;
    error = "";
    const body = new FormData();
    body.set("accountId", account?.id ?? "");
    for (const bill of chosen) {
      body.append("billIds", bill.id);
      if (bill.lastFile !== null) body.append("repeatBillIds", bill.id);
    }
    body.set("debtorName", debtorName);
    body.set("when", when);
    body.set("date", when === "date" ? date : "");
    try {
      const res = await fetch(resolve("/(app)/bills/pay/file"), {
        method: "POST",
        body,
      });
      const type = res.headers.get("content-type") ?? "";
      if (!res.ok || !type.includes("xml")) {
        const failed = type.includes("json")
          ? ((await res.json()) as { message?: string })
          : null;
        error = failed?.message ?? DOWNLOAD_FAILED;
        // The bills may have changed since the page was loaded.
        await refreshAll().catch((e) => console.error("reload failed", e));
        return;
      }
      const url = URL.createObjectURL(await res.blob());
      const link = document.createElement("a");
      link.href = url;
      link.download = fileName(
        res.headers.get("content-disposition"),
        "kept-payments.xml",
      );
      link.click();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
      downloaded = true;
      selected.clear();
      await refreshAll();
      await tick();
      success?.focus();
    } catch (err) {
      console.error("payment file download failed", err);
      error = DOWNLOAD_FAILED;
      await refreshAll().catch((e) => console.error("reload failed", e));
    } finally {
      pending = false;
    }
  }

  function discard(id: string) {
    discardId = id;
    discardOpen = true;
  }

  // The discarded row takes the focused button with it.
  let fileCount = untrack(() => data.recentFiles.length);
  $effect(() => {
    const count = data.recentFiles.length;
    if (count < fileCount) {
      downloaded = false;
      setTimeout(
        () => (filesSection?.querySelector("summary") ?? billsHeading)?.focus(),
        50,
      );
    }
    fileCount = count;
  });
</script>

<svelte:head>
  <title>Pay bills · Kept</title>
</svelte:head>

{#snippet billText(bill: PayableBill)}
  <span class="grid min-w-0 flex-1 gap-0.5">
    <span class="flex items-baseline justify-between gap-3">
      <span class="min-w-0 font-medium break-words">{name(bill)}</span>
      {#if bill.remaining !== null}
        <Amount
          value={bill.remaining}
          currency={bill.currency}
          class="shrink-0 text-end font-medium"
        />
      {/if}
    </span>
    <span
      class={[
        "text-sm",
        bill.overdue ? "text-destructive" : "text-muted-foreground",
      ]}
    >
      {due(bill)}
    </span>
    {#if bill.lastFile}
      <span
        class="flex items-start gap-1.5 text-sm text-amber-700 dark:text-amber-400"
      >
        <FileClockIcon class="mt-0.5 size-4 shrink-0" aria-hidden="true" />
        Already in a payment file of {prefs.date(
          localDay(bill.lastFile.createdAt),
        )}
      </span>
    {/if}
  </span>
{/snippet}

<div class="grid w-full max-w-2xl grid-cols-[minmax(0,1fr)] gap-6">
  <PageHeader
    title="Pay bills"
    back={{ href: resolve("/(app)/bills"), label: "Bills" }}
  />

  {#if data.bills.length === 0}
    <Empty.Root class="border border-dashed">
      <Empty.Header>
        <Empty.Media variant="icon"><ReceiptIcon /></Empty.Media>
        <Empty.Title>Nothing to pay</Empty.Title>
        <Empty.Description>No bill is waiting for money.</Empty.Description>
      </Empty.Header>
      <Empty.Content>
        <Button href={resolve("/(app)/bills")}>Go to bills</Button>
      </Empty.Content>
    </Empty.Root>
  {:else}
    <section class="grid gap-2" aria-labelledby="{uid}-bills">
      <h2
        id="{uid}-bills"
        bind:this={billsHeading}
        tabindex="-1"
        class="focus-visible:ring-ring/50 w-fit rounded-md font-medium outline-none focus-visible:ring-[3px]"
      >
        Bills
      </h2>
      {#if data.paidCheckFailed}
        <p class="text-muted-foreground text-sm">
          Could not check which bills are paid already.
        </p>
      {/if}
      {#if groups.payable.length === 0}
        <p
          class="text-muted-foreground rounded-lg border border-dashed p-4 text-sm"
        >
          No bill is ready for a payment file yet.
        </p>
      {:else}
        <div class="overflow-hidden rounded-lg border">
          <div
            class="bg-muted/40 flex items-center justify-between gap-3 border-b px-3"
          >
            <Label class="flex min-h-11 items-center gap-3">
              <Checkbox
                checked={chosen.length === groups.payable.length}
                indeterminate={chosen.length > 0 &&
                  chosen.length < groups.payable.length}
                onCheckedChange={(on) => selectAll(on === true)}
              />
              Select all
            </Label>
            <p
              class="text-muted-foreground text-sm tabular-nums"
              aria-live="polite"
            >
              {chosen.length} of {groups.payable.length} selected
            </p>
          </div>
          <ul class="divide-y">
            {#each groups.payable as bill (bill.id)}
              <li>
                <label
                  for={rowId(bill.id)}
                  class="hover:bg-muted/40 flex min-h-11 cursor-pointer items-start gap-3 px-3 py-2.5"
                >
                  <Checkbox
                    id={rowId(bill.id)}
                    class="mt-1"
                    checked={selected.has(bill.id)}
                    onCheckedChange={(on) => setTicked(bill.id, on === true)}
                  />
                  {@render billText(bill)}
                </label>
                {#if bill.maybePaid}
                  <p
                    class="flex flex-wrap items-center gap-x-1.5 ps-10 pe-3 pb-2 text-sm text-amber-700 dark:text-amber-400"
                  >
                    <CircleAlertIcon class="size-4" aria-hidden="true" />
                    May be paid already.
                    <a
                      href={billHref(bill.id)}
                      class="underline underline-offset-2"
                      aria-label="Check the bill of {name(bill)}"
                    >
                      Check the bill
                    </a>
                  </p>
                {/if}
              </li>
            {/each}
          </ul>
        </div>
      {/if}
    </section>

    {#if groups.blocked.length > 0}
      <section class="grid gap-2" aria-labelledby="{uid}-needs">
        <h2
          id="{uid}-needs"
          bind:this={needsHeading}
          tabindex="-1"
          class="focus-visible:ring-ring/50 w-fit rounded-md font-medium outline-none focus-visible:ring-[3px]"
        >
          Needs something first
        </h2>
        {#if lacksAddress}
          <p class="text-muted-foreground text-sm">
            Banks need the address of who you pay.
          </p>
        {/if}
        {#if readable.length > 0}
          <form method="POST" action="?/fillAddresses" use:enhance={fill}>
            {#each readable as id (id)}
              <input type="hidden" name="billIds" value={id} />
            {/each}
            <Button type="submit" variant="secondary" disabled={filling}>
              {#if filling}<Spinner />{/if}
              Read addresses from the PDFs
            </Button>
          </form>
        {/if}
        {#if fillError}
          <p class="text-destructive text-sm" role="alert">{fillError}</p>
        {/if}
        <ul class="divide-y rounded-lg border">
          {#each groups.blocked as bill (bill.id)}
            <li class="grid gap-2 p-3">
              <div class="flex">{@render billText(bill)}</div>
              <ul class="grid gap-1 text-sm">
                {#each bill.problems as problem (problem.code)}
                  <li class="flex items-start gap-1.5">
                    <CircleAlertIcon
                      class="mt-0.5 size-4 shrink-0 text-amber-600 dark:text-amber-400"
                      aria-hidden="true"
                    />
                    <span class="min-w-0 break-words">{problem.message}</span>
                  </li>
                {/each}
              </ul>
              {#if editing === bill.id}
                <AddressForm
                  {bill}
                  id="{uid}-address-{bill.id}"
                  onSaved={() => addressSaved(bill.id)}
                  onCancel={() => closeAddress(bill.id)}
                />
              {:else}
                <div class="flex flex-wrap gap-2">
                  {#if bill.problems.some((p) => p.code === "no_address")}
                    <Button
                      id="{uid}-add-{bill.id}"
                      variant="outline"
                      class="max-sm:h-11"
                      aria-label="Add address of {name(bill)}"
                      onclick={() => (editing = bill.id)}
                    >
                      Add address
                    </Button>
                  {/if}
                  {#if bill.problems.some((p) => p.code !== "no_address")}
                    <Button
                      variant="outline"
                      class="max-sm:h-11"
                      href="{billHref(bill.id)}?edit"
                      aria-label="Edit bill of {name(bill)}"
                    >
                      Edit bill
                    </Button>
                  {/if}
                </div>
              {/if}
            </li>
          {/each}
        </ul>
      </section>
    {/if}

    {#if data.accounts.length === 0}
      <Empty.Root class="border border-dashed">
        <Empty.Header>
          <Empty.Media variant="icon"><LandmarkIcon /></Empty.Media>
          <Empty.Title>No account to pay from</Empty.Title>
          <Empty.Description>
            Add the IBAN to the account you pay from. It has to be a Swiss or
            Liechtenstein IBAN.
          </Empty.Description>
        </Empty.Header>
        <Empty.Content>
          <Button href={resolve("/(app)/accounts")}>Go to accounts</Button>
        </Empty.Content>
      </Empty.Root>
    {:else}
      <!-- `contents`: the sticky summary has to be able to stick over the bills above. -->
      <form class="contents" onsubmit={ask} novalidate>
        {#if data.accounts.length === 1}
          <div class="grid gap-1">
            <h2 class="text-sm font-medium">Pay from</h2>
            <p class="break-words">
              {account?.name} ({account?.currency})
            </p>
          </div>
        {:else}
          <FormField label="Pay from" for="{uid}-account">
            <NativeSelect.Root
              id="{uid}-account"
              class="w-full"
              bind:value={accountId}
              onchange={() => (error = "")}
            >
              {#each data.accounts as a (a.id)}
                <NativeSelect.Option value={a.id}>
                  {a.name} ({a.currency})
                </NativeSelect.Option>
              {/each}
            </NativeSelect.Root>
          </FormField>
        {/if}
        {#if converted.length > 0}
          <p class="text-muted-foreground -mt-4 text-sm" role="status">
            Your bank converts {converted.join(" and ")} payments.
          </p>
        {/if}

        <fieldset class="grid gap-1">
          <legend class="mb-1 text-sm font-medium">When</legend>
          <RadioGroup.Root
            bind:value={when}
            onValueChange={() => (error = "")}
            aria-label="When"
            class="gap-0"
          >
            <Label class="flex min-h-11 items-start gap-3 py-2 font-normal">
              <RadioGroup.Item value="due" class="mt-0.5" />
              <span class="grid gap-1">
                Each on its due date
                <span class="text-muted-foreground text-xs">
                  Overdue bills are paid today.
                </span>
              </span>
            </Label>
            <Label class="flex min-h-11 items-center gap-3 font-normal">
              <RadioGroup.Item value="date" />
              All on one date
            </Label>
          </RadioGroup.Root>
          {#if when === "date"}
            <div class="grid gap-1 ps-7">
              <Input
                type="date"
                class="w-full sm:w-56"
                aria-label="Payment date"
                min={data.today}
                max={addDays(data.today, 365)}
                bind:value={date}
                oninput={() => (error = "")}
              />
              <p class="text-muted-foreground text-sm" aria-live="polite">
                {#if monday}
                  That is a weekend. Paid on Monday, {prefs.date(monday)}.
                {/if}
              </p>
            </div>
          {/if}
        </fieldset>

        <FormField label="Name of the account holder" for="{uid}-name">
          <Input
            id="{uid}-name"
            maxlength={70}
            autocomplete="off"
            bind:value={debtorName}
            oninput={() => (error = "")}
          />
        </FormField>

        {#if downloaded && chosen.length === 0}
          <div
            bind:this={success}
            tabindex="-1"
            role="status"
            class="focus-visible:ring-ring/50 rounded-lg outline-none focus-visible:ring-[3px]"
          >
            <Alert.Root>
              <CircleCheckIcon />
              <Alert.Title>File downloaded</Alert.Title>
              <Alert.Description>
                <p>
                  Upload the file in your e-banking and approve the payments
                  there. The bills are marked as paid once you import the
                  payments.
                </p>
                <a
                  href={resolve("/(app)/bills")}
                  class="underline underline-offset-2"
                >
                  Go to bills
                </a>
              </Alert.Description>
            </Alert.Root>
          </div>
        {:else}
          <div
            class="bg-background/95 grid gap-2 max-md:sticky max-md:bottom-(--bottom-bar-offset) max-md:z-10 max-md:-mx-4 max-md:border-t max-md:px-4 max-md:py-3 max-md:backdrop-blur"
          >
            <div aria-live="polite" class="grid gap-1">
              <p class="font-medium">
                {#if chosen.length === 0}
                  No bill selected
                {:else}
                  {chosen.length}
                  {chosen.length === 1
                    ? "bill"
                    : "bills"}{#each sums as sum (sum.currency)},
                    <Amount value={sum.amount} currency={sum.currency} />{/each}
                {/if}
              </p>
              {#if filed > 0}
                <p class="text-sm text-amber-700 dark:text-amber-400">
                  {filed} already in a payment file.
                </p>
              {/if}
              {#if seemPaid > 0}
                <p class="text-sm text-amber-700 dark:text-amber-400">
                  {seemPaid}
                  may be paid already.
                </p>
              {/if}
            </div>
            {#if error}
              <Alert.Root variant="destructive">
                <CircleAlertIcon />
                <Alert.Description>{error}</Alert.Description>
              </Alert.Root>
            {/if}
            <Button
              type="submit"
              class="h-11 w-full sm:w-fit"
              disabled={pending || chosen.length === 0}
            >
              {#if pending}<Spinner />{:else}<DownloadIcon />{/if}
              Download payment file
            </Button>
          </div>
        {/if}
      </form>
    {/if}
  {/if}

  {#if data.recentFiles.length > 0}
    <section bind:this={filesSection}>
      <Disclosure title="Recent files">
        <ul class="divide-y rounded-lg border">
          {#each data.recentFiles as file (file.id)}
            <li class="flex flex-wrap items-center justify-between gap-2 p-3">
              <div class="min-w-0 text-sm">
                <p class="font-medium">
                  <LocalTime ms={file.createdAt} />
                </p>
                <p class="text-muted-foreground break-words">
                  {file.accountName}, {file.count}
                  {file.count === 1 ? "bill" : "bills"}
                </p>
              </div>
              <Button
                variant="ghost"
                class="max-sm:h-11"
                onclick={() => discard(file.id)}
              >
                I did not upload it
              </Button>
            </li>
          {/each}
        </ul>
      </Disclosure>
    </section>
  {/if}
</div>

<AlertDialog.Root bind:open={confirmOpen}>
  <AlertDialog.Content>
    <AlertDialog.Header>
      <AlertDialog.Title>Pay again?</AlertDialog.Title>
      <AlertDialog.Description>
        {#if filed === 1}
          1 of these bills is already in a payment file. If you uploaded it, it
          would be paid twice.
        {:else}
          {filed} of these bills are already in a payment file. If you uploaded it,
          they would be paid twice.
        {/if}
      </AlertDialog.Description>
    </AlertDialog.Header>
    <AlertDialog.Footer>
      <AlertDialog.Cancel>Cancel</AlertDialog.Cancel>
      <Button variant="destructive" onclick={download}>Download anyway</Button>
    </AlertDialog.Footer>
  </AlertDialog.Content>
</AlertDialog.Root>

<ConfirmActionDialog
  bind:open={discardOpen}
  title="You did not upload this file?"
  description="Kept forgets that these bills were in a file. Delete the file so that nobody uploads it later."
  action="?/discardFile"
  fields={{ id: discardId }}
  confirmLabel="Forget file"
  successMessage="File forgotten"
/>
