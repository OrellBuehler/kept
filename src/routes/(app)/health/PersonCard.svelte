<script lang="ts">
  import Amount from "$lib/components/Amount.svelte";
  import { Button } from "$lib/components/ui/button";
  import * as Card from "$lib/components/ui/card";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu";
  import { HEALTH_CURRENCY } from "$lib/health";
  import { minor } from "$lib/money";
  import CircleCheckIcon from "@lucide/svelte/icons/circle-check";
  import EllipsisIcon from "@lucide/svelte/icons/ellipsis";
  import PencilIcon from "@lucide/svelte/icons/pencil";
  import Trash2Icon from "@lucide/svelte/icons/trash-2";
  import LimitBar from "./LimitBar.svelte";
  import type { HealthPerson } from "./types";

  let {
    person,
    onEdit,
    onDelete,
  }: {
    person: HealthPerson;
    onEdit: () => void;
    onDelete: () => void;
  } = $props();

  const currency = HEALTH_CURRENCY;
  const left = $derived(
    minor(Math.max(0, person.franchise.limit - person.franchise.expected)),
  );
</script>

<Card.Root>
  <Card.Header>
    <Card.Title><h2>{person.name}</h2></Card.Title>
    <Card.Action>
      <DropdownMenu.Root>
        <DropdownMenu.Trigger id="person-actions-{person.id}">
          {#snippet child({ props })}
            <Button
              {...props}
              variant="ghost"
              size="icon"
              class="-my-2 -me-2 max-sm:size-10"
              aria-label="Actions for {person.name}"
            >
              <EllipsisIcon />
            </Button>
          {/snippet}
        </DropdownMenu.Trigger>
        <DropdownMenu.Content align="end">
          <DropdownMenu.Item onSelect={onEdit}>
            <PencilIcon /> Edit
          </DropdownMenu.Item>
          {#if !person.hasCosts}
            <DropdownMenu.Item variant="destructive" onSelect={onDelete}>
              <Trash2Icon /> Delete
            </DropdownMenu.Item>
          {/if}
        </DropdownMenu.Content>
      </DropdownMenu.Root>
    </Card.Action>
  </Card.Header>
  <Card.Content class="grid grid-cols-[minmax(0,1fr)] gap-4">
    {#if person.franchise.limit === 0}
      <p class="text-xl font-semibold">No franchise</p>
    {:else if left > 0}
      <p>
        <span class="block text-3xl font-semibold tracking-tight">
          <Amount value={left} {currency} />
        </span>
        <span class="text-muted-foreground text-sm">
          of the franchise left
        </span>
      </p>
    {:else}
      <p class="flex items-center gap-2 text-xl font-semibold">
        <CircleCheckIcon
          class="size-5 shrink-0 text-emerald-600 dark:text-emerald-400"
          aria-hidden="true"
        />
        Franchise used up
      </p>
    {/if}
    {#if person.franchise.limit > 0}
      <LimitBar label="Franchise" meter={person.franchise} />
    {/if}
    <LimitBar label="Co-payment" meter={person.coPayment} />
    {#if person.costs > 0}
      <dl
        class="grid grid-cols-[minmax(0,1fr)_auto] gap-x-4 gap-y-1 border-t pt-3 text-sm"
      >
        <dt class="text-muted-foreground">You carry</dt>
        <dd class="text-end">
          <Amount value={person.own} {currency} class="font-medium" />
        </dd>
        <dt class="text-muted-foreground">Refunded</dt>
        <dd class="text-end"><Amount value={person.refunded} {currency} /></dd>
        {#if person.open > 0}
          <dt class="text-muted-foreground">Still to come</dt>
          <dd class="text-end"><Amount value={person.open} {currency} /></dd>
        {/if}
      </dl>
    {/if}
  </Card.Content>
</Card.Root>
