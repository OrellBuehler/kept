<script lang="ts">
  import { enhance } from "$app/forms";
  import { untrack } from "svelte";
  import * as Dialog from "$lib/components/ui/dialog";
  import * as NativeSelect from "$lib/components/ui/native-select";
  import { Button } from "$lib/components/ui/button";
  import { Input } from "$lib/components/ui/input";
  import { Spinner } from "$lib/components/ui/spinner";
  import Disclosure from "$lib/components/app/disclosure.svelte";
  import FormField from "$lib/components/FormField.svelte";
  import {
    categoryLabel,
    type AmountSign,
    type CategoryOption,
  } from "$lib/category-types";
  import type { FormErrors } from "$lib/form-errors";
  import { submitHandler } from "$lib/form-submit";

  interface Editable {
    id: string;
    categoryId: string;
    priority: number;
    counterpartyContains: string | null;
    descriptionContains: string | null;
    counterpartyIban: string | null;
    amountSign: AmountSign | null;
  }

  let {
    open = $bindable(false),
    rule = null,
    categories,
  }: {
    open?: boolean;
    rule?: Editable | null;
    categories: CategoryOption[];
  } = $props();

  const uid = $props.id();
  let pending = $state(false);
  let errors = $state<NonNullable<FormErrors>>({});
  let categoryId = $state("");
  let amountSign = $state("");
  const MORE = [
    "descriptionContains",
    "counterpartyIban",
    "amountSign",
    "priority",
  ];
  let moreOpen = $state(false);
  $effect(() => {
    if (MORE.some((field) => errors[field]?.length)) moreOpen = true;
  });

  $effect(() => {
    if (!open) return;
    untrack(() => {
      errors = {};
      categoryId = rule?.categoryId ?? categories[0]?.id ?? "";
      amountSign = rule?.amountSign ?? "";
      // Open when the rule already uses one of these.
      moreOpen = !!(
        rule &&
        (rule.descriptionContains ||
          rule.counterpartyIban ||
          rule.amountSign ||
          rule.priority !== 100)
      );
    });
  });

  const editing = $derived(rule !== null);
</script>

<Dialog.Root bind:open>
  <Dialog.Content class="max-h-[90dvh] overflow-y-auto">
    <Dialog.Header>
      <Dialog.Title>{editing ? "Edit rule" : "Add rule"}</Dialog.Title>
      <Dialog.Description>
        A payment gets the category when it matches every condition you set.
        Upper and lower case don't matter.
      </Dialog.Description>
    </Dialog.Header>
    <form
      method="POST"
      action={editing ? "?/updateRule" : "?/createRule"}
      class="grid gap-4 [&_[data-slot=native-select-wrapper]]:w-full"
      use:enhance={submitHandler({
        setPending: (v) => (pending = v),
        setErrors: (e) => (errors = e),
        knownFields: [
          "categoryId",
          "priority",
          "counterpartyContains",
          "descriptionContains",
          "counterpartyIban",
          "amountSign",
        ],
        successMessage: editing ? "Rule updated" : "Rule added",
        onSuccess: () => (open = false),
      })}
    >
      {#if rule}
        <input type="hidden" name="id" value={rule.id} />
      {/if}
      <FormField
        label="Payee or payer contains"
        for="{uid}-counterparty"
        errors={errors.counterpartyContains}
      >
        <Input
          id="{uid}-counterparty"
          name="counterpartyContains"
          maxlength={100}
          placeholder="Example Grocer"
          value={rule?.counterpartyContains ?? ""}
          aria-invalid={!!errors.counterpartyContains}
        />
      </FormField>
      <FormField
        label="Category"
        for="{uid}-category"
        errors={errors.categoryId}
      >
        <NativeSelect.Root
          id="{uid}-category"
          name="categoryId"
          class="w-full"
          required
          bind:value={categoryId}
        >
          {#each categories as c (c.id)}
            <NativeSelect.Option value={c.id}>
              {categoryLabel(c, categories)}
            </NativeSelect.Option>
          {/each}
        </NativeSelect.Root>
      </FormField>
      <Disclosure
        title="More options"
        hint="Description, IBAN, money in or out, priority"
        bind:open={moreOpen}
      >
        <div class="grid gap-4">
          <FormField
            label="Description contains"
            for="{uid}-description"
            errors={errors.descriptionContains}
          >
            <Input
              id="{uid}-description"
              name="descriptionContains"
              maxlength={100}
              value={rule?.descriptionContains ?? ""}
              aria-invalid={!!errors.descriptionContains}
            />
          </FormField>
          <FormField
            label="Their IBAN is"
            for="{uid}-iban"
            errors={errors.counterpartyIban}
          >
            <Input
              id="{uid}-iban"
              name="counterpartyIban"
              maxlength={42}
              class="font-mono uppercase"
              value={rule?.counterpartyIban ?? ""}
              aria-invalid={!!errors.counterpartyIban}
            />
          </FormField>
          <FormField
            label="Money in or out"
            for="{uid}-sign"
            errors={errors.amountSign}
          >
            <NativeSelect.Root
              id="{uid}-sign"
              name="amountSign"
              class="w-full"
              bind:value={amountSign}
            >
              <NativeSelect.Option value="">Any</NativeSelect.Option>
              <NativeSelect.Option value="expense">
                Money out
              </NativeSelect.Option>
              <NativeSelect.Option value="income">Money in</NativeSelect.Option>
            </NativeSelect.Root>
          </FormField>
          <FormField
            label="Priority"
            for="{uid}-priority"
            errors={errors.priority}
            hint="Lower numbers are checked first."
          >
            <Input
              id="{uid}-priority"
              name="priority"
              inputmode="numeric"
              class="tabular-nums"
              value={String(rule?.priority ?? 100)}
              aria-invalid={!!errors.priority}
            />
          </FormField>
        </div>
      </Disclosure>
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
          {editing ? "Save changes" : "Add rule"}
        </Button>
      </Dialog.Footer>
    </form>
  </Dialog.Content>
</Dialog.Root>
