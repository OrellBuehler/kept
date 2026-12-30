<script lang="ts">
  import { untrack } from "svelte";
  import { goto } from "$app/navigation";
  import { resolve } from "$app/paths";
  import { page } from "$app/state";
  import PageHeader from "$lib/components/app/page-header.svelte";
  import ConfirmActionDialog from "$lib/components/ConfirmActionDialog.svelte";
  import * as Alert from "$lib/components/ui/alert";
  import { Button } from "$lib/components/ui/button";
  import * as Card from "$lib/components/ui/card";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu";
  import * as Empty from "$lib/components/ui/empty";
  import ChevronLeftIcon from "@lucide/svelte/icons/chevron-left";
  import ChevronRightIcon from "@lucide/svelte/icons/chevron-right";
  import ClockIcon from "@lucide/svelte/icons/clock";
  import HeartPulseIcon from "@lucide/svelte/icons/heart-pulse";
  import PlusIcon from "@lucide/svelte/icons/plus";
  import UserPlusIcon from "@lucide/svelte/icons/user-plus";
  import CostDialog from "./CostDialog.svelte";
  import CostRow from "./CostRow.svelte";
  import PersonCard from "./PersonCard.svelte";
  import PersonDialog from "./PersonDialog.svelte";
  import StatementDialog from "./StatementDialog.svelte";
  import type { PageProps } from "./$types";
  import type { HealthCost, HealthPerson } from "./types";

  let { data }: PageProps = $props();

  // A bill links here with its id: its cost opens, or a new one that starts from it.
  const linkedBill = page.url.searchParams.get("bill");
  // svelte-ignore state_referenced_locally
  const linkedCost = data.costs.find(
    (c) => linkedBill !== null && c.billId === linkedBill,
  );

  let personOpen = $state(false);
  // svelte-ignore state_referenced_locally
  let costOpen = $state(linkedBill !== null && data.people.length > 0);
  let statementOpen = $state(false);
  let removeOpen = $state(false);
  let deleteCostOpen = $state(false);
  let deletePersonOpen = $state(false);
  let person = $state<HealthPerson | null>(null);
  let cost = $state<HealthCost | null>(linkedCost ?? null);
  let startBill = $state<string | null>(linkedCost ? null : linkedBill);

  // Focus is put back by hand: what opened a dialog can be gone when it closes.
  let region = $state<HTMLElement | null>(null);
  let returnId = "";

  function returnFocus(event: Event) {
    event.preventDefault();
    (document.getElementById(returnId) ?? region)?.focus();
  }

  const several = $derived(data.people.length > 1);
  const names = $derived(new Map(data.people.map((p) => [p.id, p.name])));
  const groups = $derived(
    [
      {
        title: "Still open",
        costs: data.costs.filter((c) =>
          ["to_submit", "submitted", "at_insurer", "refund_due"].includes(
            c.status,
          ),
        ),
      },
      {
        title: "Done",
        costs: data.costs.filter((c) =>
          ["refunded", "own", "settled"].includes(c.status),
        ),
      },
    ].filter((g) => g.costs.length > 0),
  );
  const firstYear = $derived(Math.min(...data.years, data.currentYear - 1));
  const lastYear = $derived(Math.max(...data.years, data.currentYear + 1));

  const yearHref = (year: number) => `${resolve("/(app)/health")}?year=${year}`;

  function editPerson(p: HealthPerson | null) {
    returnId = p ? `person-actions-${p.id}` : "";
    person = p;
    personOpen = true;
  }

  function editCost(c: HealthCost | null, bill: string | null = null) {
    returnId = c ? `cost-actions-${c.id}` : "add-cost";
    cost = c;
    startBill = bill;
    costOpen = true;
  }

  function act(c: HealthCost, show: () => void) {
    returnId = `cost-actions-${c.id}`;
    cost = c;
    show();
  }

  async function show(year: number) {
    // eslint-disable-next-line svelte/no-navigation-without-resolve
    await goto(yearHref(year), { replace: true, reset: false });
  }

  // The address keeps no bill once its dialog is closed, or a reload would open it again.
  $effect(() => {
    if (costOpen) return;
    untrack(() => {
      if (page.url.searchParams.has("bill") && data.people.length > 0) {
        void show(data.year);
      }
    });
  });
</script>

<svelte:head>
  <title>Health costs {data.year} · Kept</title>
</svelte:head>

{#snippet setUp()}
  <Button onclick={() => editPerson(null)}>
    <PlusIcon /> Enter your franchise
  </Button>
{/snippet}

<div bind:this={region} tabindex="-1" class="outline-none">
  {#if data.people.length === 0}
    <PageHeader title="Health costs" class="mb-6" />
    <Empty.Root class="border border-dashed">
      <Empty.Header>
        <Empty.Media variant="icon"><HeartPulseIcon /></Empty.Media>
        <Empty.Title>See what your health insurer still owes you</Empty.Title>
        <Empty.Description>
          Follow the bills of doctors, pharmacies and hospitals: what was
          refunded, what is still to come and how much of the franchise is used.
        </Empty.Description>
      </Empty.Header>
      <Empty.Content>{@render setUp()}</Empty.Content>
    </Empty.Root>
  {:else}
    <PageHeader
      title="Health costs"
      description="By the year of the treatment."
      class="mb-6"
    >
      {#snippet actions()}
        <nav class="flex items-center gap-1" aria-label="Year">
          <Button
            variant="outline"
            size="icon"
            aria-label="Previous year"
            disabled={data.year <= firstYear}
            href={yearHref(data.year - 1)}
          >
            <ChevronLeftIcon />
          </Button>
          <span class="min-w-16 text-center text-sm font-medium">
            {data.year}
          </span>
          <Button
            variant="outline"
            size="icon"
            aria-label="Next year"
            disabled={data.year >= lastYear}
            href={yearHref(data.year + 1)}
          >
            <ChevronRightIcon />
          </Button>
        </nav>
        <Button id="add-cost" onclick={() => editCost(null)}>
          <PlusIcon /> Add cost
        </Button>
      {/snippet}
      {#snippet menu()}
        <DropdownMenu.Item onSelect={() => editPerson(null)}>
          <UserPlusIcon /> Add person
        </DropdownMenu.Item>
      {/snippet}
    </PageHeader>

    <div class="grid grid-cols-[minmax(0,1fr)] gap-4">
      {#each data.open as other (other.year)}
        <Alert.Root>
          <ClockIcon />
          <Alert.Description>
            <p>
              {other.count === 1 ? "1 cost" : `${other.count} costs`} of {other.year}
              {other.count === 1 ? "is" : "are"} still open.
              <!-- eslint-disable svelte/no-navigation-without-resolve -->
              <a
                href={yearHref(other.year)}
                class="text-foreground font-medium underline underline-offset-4"
              >
                <!-- eslint-enable svelte/no-navigation-without-resolve -->
                Show {other.year}
              </a>
            </p>
          </Alert.Description>
        </Alert.Root>
      {/each}

      <div
        class="grid grid-cols-[minmax(0,1fr)] items-start gap-4 lg:grid-cols-[22rem_minmax(0,1fr)]"
      >
        <div class="grid grid-cols-[minmax(0,1fr)] gap-4">
          {#each data.people as p (p.id)}
            <PersonCard
              person={p}
              onEdit={() => editPerson(p)}
              onDelete={() => {
                returnId = "";
                person = p;
                deletePersonOpen = true;
              }}
            />
          {/each}
        </div>
        <div class="grid grid-cols-[minmax(0,1fr)] gap-4">
          {#each groups as group (group.title)}
            <Card.Root class="gap-2">
              <Card.Header>
                <Card.Title><h2>{group.title}</h2></Card.Title>
              </Card.Header>
              <Card.Content>
                <ul class="divide-y">
                  {#each group.costs as c (c.id)}
                    <CostRow
                      cost={c}
                      person={several ? (names.get(c.personId) ?? null) : null}
                      refund={data.payments.find(
                        (p) => p.id === c.refundTransactionId,
                      )}
                      onEdit={() => editCost(c)}
                      onStatement={() => act(c, () => (statementOpen = true))}
                      onRemoveStatement={() =>
                        act(c, () => (removeOpen = true))}
                      onDelete={() => act(c, () => (deleteCostOpen = true))}
                    />
                  {/each}
                </ul>
              </Card.Content>
            </Card.Root>
          {:else}
            <Empty.Root class="border border-dashed">
              <Empty.Header>
                <Empty.Title>No health costs in {data.year}</Empty.Title>
                <Empty.Description>
                  Add the bill of a doctor, or open a bill and choose “Health
                  cost” from its menu.
                </Empty.Description>
              </Empty.Header>
            </Empty.Root>
          {/each}
        </div>
      </div>
    </div>
  {/if}
</div>

<PersonDialog
  bind:open={personOpen}
  {person}
  year={data.year}
  suggestedName={data.people.length === 0 ? "Me" : ""}
  onSaved={() => {
    if (linkedBill && page.url.searchParams.has("bill")) {
      editCost(null, linkedBill);
    }
  }}
  onCloseAutoFocus={returnFocus}
/>

<CostDialog
  bind:open={costOpen}
  {cost}
  {startBill}
  people={data.people}
  bills={data.bills}
  today={data.today}
  onSaved={(year) => {
    if (year !== data.year) void show(year);
  }}
  onCloseAutoFocus={returnFocus}
/>

<StatementDialog
  bind:open={statementOpen}
  {cost}
  person={data.people.find((p) => p.id === cost?.personId)}
  payments={data.payments}
  onCloseAutoFocus={returnFocus}
/>

<ConfirmActionDialog
  bind:open={removeOpen}
  title="Remove the statement?"
  description="The cost is open again, with an estimate of what you carry. A linked payment stays in your account."
  action="?/removeStatement"
  fields={{ id: cost?.id ?? "" }}
  confirmLabel="Remove"
  successMessage="Statement removed"
  onCloseAutoFocus={returnFocus}
/>

<ConfirmActionDialog
  bind:open={deleteCostOpen}
  title="Delete this health cost?"
  description="Its bill and payments are not affected."
  action="?/deleteCost"
  fields={{ id: cost?.id ?? "" }}
  successMessage="Health cost deleted"
  onCloseAutoFocus={returnFocus}
/>

<ConfirmActionDialog
  bind:open={deletePersonOpen}
  title="Delete {person?.name ?? 'this person'}?"
  description="The franchise you entered goes too."
  action="?/deletePerson"
  fields={{ id: person?.id ?? "" }}
  successMessage="Person deleted"
  onCloseAutoFocus={returnFocus}
/>
