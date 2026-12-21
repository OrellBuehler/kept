<script lang="ts">
  import ChevronRightIcon from "@lucide/svelte/icons/chevron-right";
  import { Button } from "$lib/components/ui/button";
  import * as Card from "$lib/components/ui/card";
  import * as Collapsible from "$lib/components/ui/collapsible";
  import AllocationRow from "./AllocationRow.svelte";
  import DismissedRow from "./DismissedRow.svelte";
  import type { PageProps } from "./$types";

  let {
    allocations,
    dismissed,
    currency,
  }: {
    allocations: PageProps["data"]["allocations"];
    dismissed: PageProps["data"]["dismissed"];
    currency: string;
  } = $props();
</script>

{#if allocations.length > 0}
  <Card.Root>
    <Card.Header>
      <h2 class="text-base leading-none font-semibold">Payments</h2>
    </Card.Header>
    <Card.Content>
      <ul class="divide-y rounded-lg border">
        {#each allocations as allocation (allocation.id)}
          <AllocationRow {allocation} {currency} />
        {/each}
      </ul>
    </Card.Content>
  </Card.Root>
{/if}

{#if dismissed.length > 0}
  <Collapsible.Root>
    <Collapsible.Trigger>
      {#snippet child({ props })}
        <Button {...props} variant="ghost" size="sm" class="group w-fit">
          <ChevronRightIcon
            class="transition-transform group-data-[state=open]:rotate-90 motion-reduce:transition-none"
          />
          Dismissed suggestions ({dismissed.length})
        </Button>
      {/snippet}
    </Collapsible.Trigger>
    <Collapsible.Content>
      <ul class="bg-card mt-2 divide-y rounded-lg border">
        {#each dismissed as transaction (transaction.id)}
          <DismissedRow {transaction} />
        {/each}
      </ul>
    </Collapsible.Content>
  </Collapsible.Root>
{/if}
