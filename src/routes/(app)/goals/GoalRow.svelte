<script lang="ts">
  import Amount from "$lib/components/Amount.svelte";
  import { Button } from "$lib/components/ui/button";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu";
  import { Progress } from "$lib/components/ui/progress";
  import { usePreferences } from "$lib/preferences.svelte";
  import { cn } from "$lib/utils";
  import CheckIcon from "@lucide/svelte/icons/check";
  import MoreHorizontalIcon from "@lucide/svelte/icons/ellipsis";
  import PencilIcon from "@lucide/svelte/icons/pencil";
  import Trash2Icon from "@lucide/svelte/icons/trash-2";
  import TriangleAlertIcon from "@lucide/svelte/icons/triangle-alert";
  import type { PageData } from "./$types";

  type Goal = PageData["goals"][number];

  let {
    goal,
    onEdit,
    onDelete,
  }: {
    goal: Goal;
    onEdit: (goal: Goal) => void;
    onDelete: (goal: Goal) => void;
  } = $props();

  const prefs = usePreferences();
  const reached = $derived(goal.status === "reached");
</script>

<li class="grid grid-cols-[minmax(0,1fr)] gap-2 py-4">
  <div class="flex items-start gap-2">
    <div class="min-w-0 flex-1">
      <h2
        class={cn(
          "font-medium wrap-anywhere",
          reached && "text-muted-foreground",
        )}
      >
        {goal.name}
      </h2>
      <p class="text-muted-foreground text-xs wrap-anywhere">
        {goal.accountName}{goal.accountArchived ? " (archived)" : ""}
      </p>
    </div>
    <DropdownMenu.Root>
      <DropdownMenu.Trigger id="goal-actions-{goal.id}">
        {#snippet child({ props })}
          <Button
            {...props}
            variant="ghost"
            size="icon"
            class="-me-2 max-sm:size-10"
            aria-label="Actions for {goal.name}"
          >
            <MoreHorizontalIcon />
          </Button>
        {/snippet}
      </DropdownMenu.Trigger>
      <DropdownMenu.Content align="end">
        <DropdownMenu.Item onSelect={() => onEdit(goal)}>
          <PencilIcon /> Edit
        </DropdownMenu.Item>
        <DropdownMenu.Item
          variant="destructive"
          onSelect={() => onDelete(goal)}
        >
          <Trash2Icon /> Delete
        </DropdownMenu.Item>
      </DropdownMenu.Content>
    </DropdownMenu.Root>
  </div>
  <Progress
    value={goal.percent}
    max={100}
    aria-label="{goal.name}: saved so far"
    class={cn(reached && "opacity-60")}
  />
  <div class="flex flex-wrap justify-between gap-x-3 text-sm">
    <p>
      <Amount value={goal.saved} currency={goal.currency} /> of
      <Amount value={goal.target} currency={goal.currency} />
    </p>
    <p class="text-muted-foreground tabular-nums">{goal.percent}%</p>
  </div>
  {#if reached}
    <p class="text-muted-foreground flex items-center gap-1.5 text-sm">
      <CheckIcon class="size-4 shrink-0" aria-hidden="true" /> Reached
    </p>
  {:else if goal.status === "overdue" && goal.targetDate}
    <p class="flex gap-1.5 text-sm text-amber-700 dark:text-amber-400">
      <TriangleAlertIcon class="mt-0.5 size-4 shrink-0" aria-hidden="true" />
      <span>
        Was due on {prefs.date(goal.targetDate)},
        <Amount value={goal.remaining} currency={goal.currency} /> missing
      </span>
    </p>
  {:else if goal.targetDate && goal.monthly !== null && goal.monthsLeft !== 1}
    <p class="text-sm font-medium">
      <Amount value={goal.monthly} currency={goal.currency} /> a month until
      {prefs.month(goal.targetDate.slice(0, 7))}
    </p>
  {:else}
    <p class="text-sm font-medium">
      <Amount value={goal.remaining} currency={goal.currency} /> to go{goal.targetDate
        ? ` by ${prefs.date(goal.targetDate)}`
        : ""}
    </p>
  {/if}
</li>
