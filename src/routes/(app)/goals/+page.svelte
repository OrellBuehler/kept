<script lang="ts">
  import { resolve } from "$app/paths";
  import PageHeader from "$lib/components/app/page-header.svelte";
  import ConfirmActionDialog from "$lib/components/ConfirmActionDialog.svelte";
  import { Button } from "$lib/components/ui/button";
  import * as Card from "$lib/components/ui/card";
  import * as Empty from "$lib/components/ui/empty";
  import PlusIcon from "@lucide/svelte/icons/plus";
  import TargetIcon from "@lucide/svelte/icons/target";
  import type { PageData, PageProps } from "./$types";
  import GoalFormDialog from "./GoalFormDialog.svelte";
  import GoalRow from "./GoalRow.svelte";

  type Goal = PageData["goals"][number];

  let { data }: PageProps = $props();

  let formOpen = $state(false);
  let editing = $state<Goal | null>(null);
  let deleteOpen = $state(false);
  let deleting = $state<Goal | null>(null);

  // Focus is put back by hand: the menu item or empty-state button that opened a
  // dialog is gone when it closes, and SvelteKit resets focus after an action.
  let region = $state<HTMLElement | null>(null);
  let returnId: string | null = null;

  function restoreFocus() {
    (document.getElementById(returnId ?? "") ?? region)?.focus();
  }

  function returnFocus(event: Event) {
    event.preventDefault();
    restoreFocus();
  }

  $effect(() => {
    void data.goals;
    if (returnId === null) return;
    const timer = setTimeout(() => {
      if (document.activeElement === document.body) restoreFocus();
    }, 50);
    return () => clearTimeout(timer);
  });

  const canAdd = $derived(data.accounts.length > 0);
  const sharedAccount = $derived(
    new Set(data.goals.map((g) => g.accountId)).size < data.goals.length,
  );

  function add() {
    returnId = data.goals.length > 0 ? "add-goal" : "";
    editing = null;
    formOpen = true;
  }
  function edit(goal: Goal) {
    returnId = `goal-actions-${goal.id}`;
    editing = goal;
    formOpen = true;
  }
  function askDelete(goal: Goal) {
    returnId = `goal-actions-${goal.id}`;
    deleting = goal;
    deleteOpen = true;
  }
</script>

<svelte:head>
  <title>Savings goals · Kept</title>
</svelte:head>

{#snippet addButton()}
  <Button id="add-goal" onclick={add}>
    <PlusIcon /> Add goal
  </Button>
{/snippet}

{#snippet accountsButton()}
  <Button variant="outline" href={resolve("/(app)/accounts")}>
    Go to accounts
  </Button>
{/snippet}

<div bind:this={region} tabindex="-1" class="outline-none">
  <PageHeader
    title="Savings goals"
    class="mb-4"
    actions={data.goals.length > 0 && canAdd ? addButton : undefined}
  />

  {#if data.goals.length === 0}
    <Empty.Root class="border border-dashed">
      <Empty.Header>
        <Empty.Media variant="icon"><TargetIcon /></Empty.Media>
        <Empty.Title>No savings goals yet</Empty.Title>
        <Empty.Description>
          {canAdd
            ? "Set an amount to reach on one of your accounts and see how far you are."
            : "A goal needs an account that holds money, such as a savings account. Add one first."}
        </Empty.Description>
      </Empty.Header>
      <Empty.Content>
        {#if canAdd}
          {@render addButton()}
        {:else}
          {@render accountsButton()}
        {/if}
      </Empty.Content>
    </Empty.Root>
  {:else}
    <div class="grid grid-cols-[minmax(0,1fr)] gap-3">
      {#if !canAdd}
        <div class="flex flex-wrap items-center gap-3">
          <p class="text-muted-foreground text-sm">
            No account can take a new goal.
          </p>
          {@render accountsButton()}
        </div>
      {/if}
      <Card.Root class="py-0">
        <Card.Content>
          <ul class="divide-y" aria-label="Savings goals">
            {#each data.goals as goal (goal.id)}
              <GoalRow {goal} onEdit={edit} onDelete={askDelete} />
            {/each}
          </ul>
        </Card.Content>
      </Card.Root>
      {#if sharedAccount}
        <p class="text-muted-foreground text-xs">
          Goals on the same account share its balance, the earliest date first.
        </p>
      {/if}
    </div>
  {/if}
</div>

<GoalFormDialog
  bind:open={formOpen}
  goal={editing}
  accounts={data.accounts}
  today={data.today}
  onCloseAutoFocus={returnFocus}
/>

<ConfirmActionDialog
  bind:open={deleteOpen}
  title="Delete {deleting?.name ?? 'this goal'}?"
  description="Your account and payments are not affected."
  action="?/delete"
  fields={{ id: deleting?.id ?? "" }}
  successMessage="Goal deleted"
  onCloseAutoFocus={returnFocus}
/>
