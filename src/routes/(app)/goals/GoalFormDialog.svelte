<script lang="ts">
  import { enhance } from "$app/forms";
  import { untrack } from "svelte";
  import Amount from "$lib/components/Amount.svelte";
  import FormField from "$lib/components/FormField.svelte";
  import { Button } from "$lib/components/ui/button";
  import * as Dialog from "$lib/components/ui/dialog";
  import { Input } from "$lib/components/ui/input";
  import * as NativeSelect from "$lib/components/ui/native-select";
  import { Spinner } from "$lib/components/ui/spinner";
  import type { FormErrors } from "$lib/form-errors";
  import { submitHandler } from "$lib/form-submit";
  import { currencyExponent, toDecimalString } from "$lib/money";
  import type { PageData } from "./$types";

  let {
    open = $bindable(false),
    goal = null,
    accounts,
    today,
    onCloseAutoFocus,
  }: {
    open?: boolean;
    goal?: PageData["goals"][number] | null;
    accounts: PageData["accounts"];
    today: string;
    onCloseAutoFocus: (event: Event) => void;
  } = $props();

  const uid = $props.id();
  let pending = $state(false);
  let errors = $state<NonNullable<FormErrors>>({});
  let accountId = $state("");

  $effect(() => {
    if (!open) return;
    untrack(() => {
      errors = {};
      accountId = goal?.accountId ?? accounts[0]?.id ?? "";
    });
  });

  // A goal can sit on an account that takes no new ones, such as an archived one.
  const options = $derived(
    goal && !accounts.some((a) => a.id === goal.accountId)
      ? [
          ...accounts,
          {
            id: goal.accountId,
            name: goal.accountArchived
              ? `${goal.accountName} (archived)`
              : goal.accountName,
            currency: goal.currency,
            free: null,
            joint: false,
          },
        ]
      : accounts,
  );
  const account = $derived(options.find((a) => a.id === accountId));
  const targetText = $derived(
    goal ? toDecimalString(goal.target, currencyExponent(goal.currency)) : "",
  );
</script>

<Dialog.Root bind:open>
  <Dialog.Content class="max-h-[90dvh] overflow-y-auto" {onCloseAutoFocus}>
    <Dialog.Header>
      <Dialog.Title>{goal ? "Edit goal" : "Add goal"}</Dialog.Title>
      <Dialog.Description>
        An amount to reach with the balance of an account.
      </Dialog.Description>
    </Dialog.Header>
    <form
      method="POST"
      action={goal ? "?/update" : "?/create"}
      class="grid gap-4 [&_[data-slot=native-select-wrapper]]:w-full"
      use:enhance={submitHandler({
        setPending: (v) => (pending = v),
        setErrors: (e) => (errors = e),
        knownFields: ["name", "accountId", "target", "targetDate"],
        successMessage: goal ? "Goal updated" : "Goal added",
        onSuccess: () => (open = false),
      })}
    >
      {#if goal}
        <input type="hidden" name="id" value={goal.id} />
      {/if}
      <FormField label="Name" for="{uid}-name" errors={errors.name}>
        <Input
          id="{uid}-name"
          name="name"
          required
          maxlength={100}
          autocomplete="off"
          placeholder="Holiday"
          value={goal?.name ?? ""}
          aria-invalid={!!errors.name}
        />
      </FormField>
      <FormField label="Account" for="{uid}-account" errors={errors.accountId}>
        <NativeSelect.Root
          id="{uid}-account"
          name="accountId"
          class="w-full"
          required
          bind:value={accountId}
          aria-invalid={!!errors.accountId}
          aria-describedby="{uid}-free"
        >
          {#each options as a (a.id)}
            <NativeSelect.Option value={a.id}>{a.name}</NativeSelect.Option>
          {/each}
        </NativeSelect.Root>
        <p
          id="{uid}-free"
          class="text-muted-foreground text-xs"
          aria-live="polite"
        >
          {#if account && account.free !== null}
            <Amount value={account.free} currency={account.currency} /> not yet used
            by a goal{account.joint
              ? ". The whole balance counts, not only your share."
              : ""}
          {/if}
        </p>
      </FormField>
      <FormField
        label={account
          ? `Target amount (${account.currency})`
          : "Target amount"}
        for="{uid}-target"
        errors={errors.target}
      >
        <Input
          id="{uid}-target"
          name="target"
          required
          inputmode="decimal"
          class="tabular-nums"
          placeholder="5000.00"
          value={targetText}
          aria-invalid={!!errors.target}
        />
      </FormField>
      <FormField
        label="Date (optional)"
        for="{uid}-date"
        errors={errors.targetDate}
      >
        <Input
          id="{uid}-date"
          name="targetDate"
          type="date"
          min={goal ? undefined : today}
          value={goal?.targetDate ?? ""}
          aria-invalid={!!errors.targetDate}
        />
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
          onclick={() => (open = false)}
          disabled={pending}
        >
          Cancel
        </Button>
        <Button type="submit" disabled={pending}>
          {#if pending}<Spinner />{/if}
          {goal ? "Save" : "Add goal"}
        </Button>
      </Dialog.Footer>
    </form>
  </Dialog.Content>
</Dialog.Root>
