<script lang="ts">
  import { enhance } from "$app/forms";
  import { untrack } from "svelte";
  import FormField from "$lib/components/FormField.svelte";
  import { Button } from "$lib/components/ui/button";
  import * as Dialog from "$lib/components/ui/dialog";
  import { Input } from "$lib/components/ui/input";
  import * as NativeSelect from "$lib/components/ui/native-select";
  import { Spinner } from "$lib/components/ui/spinner";
  import type { FormErrors } from "$lib/form-errors";
  import { submitHandler } from "$lib/form-submit";
  import {
    CHILD_FRANCHISES,
    FRANCHISES,
    HEALTH_CURRENCY,
    isChild,
  } from "$lib/health";
  import { minor } from "$lib/money";
  import { usePreferences } from "$lib/preferences.svelte";
  import type { HealthPerson } from "./types";

  let {
    open = $bindable(false),
    person,
    year,
    suggestedName,
    onSaved,
    onCloseAutoFocus,
  }: {
    open?: boolean;
    /** Null to add one. */
    person: HealthPerson | null;
    year: number;
    suggestedName: string;
    onSaved: () => void;
    onCloseAutoFocus: (event: Event) => void;
  } = $props();

  const uid = $props.id();
  const prefs = usePreferences();
  let pending = $state(false);
  let errors = $state<NonNullable<FormErrors>>({});
  let birthYear = $state("");
  let franchise = $state("300");
  let chosen = $state(false);

  $effect(() => {
    if (!open) return;
    untrack(() => {
      errors = {};
      birthYear = person?.birthYear?.toString() ?? "";
      franchise = person ? String(person.franchise.limit / 100) : "300";
      chosen = person !== null;
    });
  });

  const child = $derived(
    isChild(/^\d{4}$/.test(birthYear) ? Number(birthYear) : null, year),
  );
  // One that is set stays in the list, whatever the law offers now.
  const options = $derived(
    [
      ...new Set([
        ...(child ? CHILD_FRANCHISES : FRANCHISES),
        ...(person ? [person.franchise.limit / 100] : []),
      ]),
    ].sort((a, b) => a - b),
  );

  // The lowest is what applies to those who chose none.
  function birthYearChanged() {
    if (!chosen || !options.map(String).includes(franchise)) {
      franchise = String(options[0]);
    }
  }
</script>

<Dialog.Root bind:open>
  <Dialog.Content class="max-h-[90dvh] overflow-y-auto" {onCloseAutoFocus}>
    <Dialog.Header>
      <Dialog.Title>
        {person ? `Edit ${person.name}` : "Add person"}
      </Dialog.Title>
      <Dialog.Description>
        Everyone in the household has a franchise of their own.
      </Dialog.Description>
    </Dialog.Header>
    <form
      method="POST"
      action="?/savePerson"
      class="grid gap-4 [&_[data-slot=native-select-wrapper]]:w-full"
      use:enhance={submitHandler({
        setPending: (v) => (pending = v),
        setErrors: (e) => (errors = e),
        knownFields: ["name", "birthYear", "franchise"],
        successMessage: person ? "Saved" : "Person added",
        onSuccess: () => (open = false),
        onApplied: onSaved,
      })}
    >
      {#if person}<input type="hidden" name="id" value={person.id} />{/if}
      <input type="hidden" name="year" value={year} />
      <FormField label="Name" for="{uid}-name" errors={errors.name}>
        <Input
          id="{uid}-name"
          name="name"
          required
          maxlength={100}
          autocomplete="off"
          value={person?.name ?? suggestedName}
          aria-invalid={!!errors.name}
        />
      </FormField>
      <FormField
        label="Year of birth (children only)"
        for="{uid}-birth"
        errors={errors.birthYear}
        hint="Up to 18 the co-payment stops at {prefs.amount(
          minor(35000),
          HEALTH_CURRENCY,
          true,
        )} a year instead of {prefs.amount(
          minor(70000),
          HEALTH_CURRENCY,
          true,
        )}."
      >
        <Input
          id="{uid}-birth"
          name="birthYear"
          inputmode="numeric"
          maxlength={4}
          autocomplete="off"
          class="tabular-nums"
          bind:value={birthYear}
          onchange={birthYearChanged}
          aria-invalid={!!errors.birthYear}
        />
      </FormField>
      <FormField
        label="Franchise from {year} on"
        for="{uid}-franchise"
        errors={errors.franchise}
        hint="You find it on your insurance policy."
      >
        <NativeSelect.Root
          id="{uid}-franchise"
          name="franchise"
          class="w-full"
          bind:value={franchise}
          onchange={() => (chosen = true)}
          aria-invalid={!!errors.franchise}
        >
          {#each options as value (value)}
            <NativeSelect.Option value={String(value)}>
              {prefs.amount(minor(value * 100), HEALTH_CURRENCY, true)}
            </NativeSelect.Option>
          {/each}
        </NativeSelect.Root>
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
          {person ? "Save" : "Add person"}
        </Button>
      </Dialog.Footer>
    </form>
  </Dialog.Content>
</Dialog.Root>
