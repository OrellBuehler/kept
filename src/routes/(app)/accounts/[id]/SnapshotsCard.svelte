<script lang="ts">
  import { enhance } from "$app/forms";
  import * as Dialog from "$lib/components/ui/dialog";
  import * as Sheet from "$lib/components/ui/sheet";
  import { Button } from "$lib/components/ui/button";
  import { Input } from "$lib/components/ui/input";
  import { Spinner } from "$lib/components/ui/spinner";
  import Amount from "$lib/components/Amount.svelte";
  import ConfirmActionDialog from "$lib/components/ConfirmActionDialog.svelte";
  import FormField from "$lib/components/FormField.svelte";
  import { todayIso } from "$lib/format";
  import type { FormErrors } from "$lib/form-errors";
  import { submitHandler } from "$lib/form-submit";
  import PlusIcon from "@lucide/svelte/icons/plus";
  import Trash2Icon from "@lucide/svelte/icons/trash-2";
  import type { PageData } from "./$types";
  import { usePreferences } from "$lib/preferences.svelte";

  const prefs = usePreferences();

  type Snapshot = PageData["snapshots"][number];

  let {
    snapshots,
    currency,
    holdings = false,
    portfolios = false,
    debt = false,
    inline = false,
    open = $bindable(false),
  }: {
    snapshots: Snapshot[];
    currency: string;
    /** The account has holdings: a recorded balance is the cash balance only. */
    holdings?: boolean;
    /** The account has portfolios: their values are tracked separately. */
    portfolios?: boolean;
    /** A mortgage or loan: a balance is typed as what is owed. */
    debt?: boolean;
    /** Part of the page instead of a side panel. */
    inline?: boolean;
    open?: boolean;
  } = $props();

  const uid = $props.id();
  let addOpen = $state(false);
  let pending = $state(false);
  let errors = $state<NonNullable<FormErrors>>({});
  let deleting = $state<Snapshot | null>(null);
  let deleteOpen = $state(false);

  const hint = $derived(
    portfolios
      ? "Once a portfolio has a value, the account is worth its portfolios. Recorded balances then only shape the history before that."
      : holdings
        ? "Record the cash balance only. Holdings are added on top."
        : "The balance on a given day, for accounts you do not import.",
  );

  $effect(() => {
    if (addOpen) errors = {};
  });

  function askDelete(s: Snapshot) {
    deleting = s;
    deleteOpen = true;
  }
</script>

{#snippet body()}
  <div>
    <Button variant="outline" onclick={() => (addOpen = true)}>
      <PlusIcon /> Record balance
    </Button>
  </div>
  {#if snapshots.length === 0}
    <p
      class="text-muted-foreground rounded-lg border border-dashed p-4 text-sm"
    >
      No balance recorded yet.
    </p>
  {:else}
    <ul class="bg-card divide-y rounded-lg border">
      {#each snapshots as s (s.id)}
        <li class="flex min-h-12 items-center gap-3 px-3 py-2">
          <span class="grid min-w-0 flex-1">
            <span class="text-sm">{prefs.date(s.date)}</span>
            {#if s.note || s.source !== "manual"}
              <span class="text-muted-foreground truncate text-xs">
                {s.note ?? "From a statement"}
              </span>
            {/if}
          </span>
          <Amount value={s.amount} {currency} class="text-sm font-medium" />
          <span class="flex w-9 justify-end">
            {#if s.source === "manual"}
              <Button
                variant="ghost"
                size="icon"
                aria-label="Delete the balance of {prefs.date(s.date)}"
                onclick={() => askDelete(s)}
              >
                <Trash2Icon />
              </Button>
            {/if}
          </span>
        </li>
      {/each}
    </ul>
  {/if}
{/snippet}

{#if inline}
  <section
    class="grid grid-cols-[minmax(0,1fr)] gap-3"
    aria-labelledby="{uid}-heading"
  >
    <div>
      <h2 id="{uid}-heading" class="text-lg font-semibold">
        Recorded balances
      </h2>
      <p class="text-muted-foreground text-sm">{hint}</p>
    </div>
    {@render body()}
  </section>
{:else}
  <Sheet.Root bind:open>
    <Sheet.Content class="w-full overflow-y-auto sm:max-w-md">
      <Sheet.Header class="pe-12">
        <Sheet.Title>Recorded balances</Sheet.Title>
        <Sheet.Description>{hint}</Sheet.Description>
      </Sheet.Header>
      <div class="grid gap-3 px-4 pb-4">
        {@render body()}
      </div>
    </Sheet.Content>
  </Sheet.Root>
{/if}

<Dialog.Root bind:open={addOpen}>
  <Dialog.Content class="max-h-[90dvh] overflow-y-auto">
    <Dialog.Header>
      <Dialog.Title>Record balance</Dialog.Title>
      <Dialog.Description>
        {debt
          ? "What you owed at the end of the chosen day."
          : "The balance at the end of the chosen day."}
      </Dialog.Description>
    </Dialog.Header>
    <form
      method="POST"
      action="?/addSnapshot"
      class="grid gap-4"
      use:enhance={submitHandler({
        setPending: (v) => (pending = v),
        setErrors: (e) => (errors = e),
        knownFields: ["date", "amount", "note"],
        successMessage: "Balance recorded",
        onSuccess: () => (addOpen = false),
      })}
    >
      <FormField label="Date" for="{uid}-date" errors={errors.date}>
        <Input
          id="{uid}-date"
          name="date"
          type="date"
          required
          value={todayIso()}
          aria-invalid={!!errors.date}
        />
      </FormField>
      <FormField
        label="{debt ? 'Amount owed' : 'Balance'} ({currency})"
        for="{uid}-amount"
        errors={errors.amount}
        hint={debt ? undefined : "Use a minus sign for a negative balance."}
      >
        <Input
          id="{uid}-amount"
          name="amount"
          inputmode="decimal"
          autocomplete="off"
          required
          class="text-end tabular-nums"
          placeholder="0.00"
          aria-invalid={!!errors.amount}
        />
      </FormField>
      <FormField label="Note (optional)" for="{uid}-note" errors={errors.note}>
        <Input id="{uid}-note" name="note" maxlength={1000} />
      </FormField>
      {#if errors.form?.length}
        <p class="text-destructive text-sm" role="alert">
          {errors.form.join(" ")}
        </p>
      {/if}
      <Dialog.Footer>
        <Button
          type="button"
          variant="outline"
          onclick={() => (addOpen = false)}
          disabled={pending}
        >
          Cancel
        </Button>
        <Button type="submit" disabled={pending}>
          {#if pending}<Spinner />{/if}
          Record balance
        </Button>
      </Dialog.Footer>
    </form>
  </Dialog.Content>
</Dialog.Root>

<ConfirmActionDialog
  bind:open={deleteOpen}
  title="Delete this balance?"
  description="The balance recorded on {deleting
    ? prefs.date(deleting.date)
    : ''} will be removed. Your payments are not affected."
  action="?/deleteSnapshot"
  fields={{ snapshotId: deleting?.id ?? "" }}
  successMessage="Balance deleted"
/>
