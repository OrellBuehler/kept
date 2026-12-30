<script lang="ts">
  import { enhance } from "$app/forms";
  import { untrack } from "svelte";
  import * as Dialog from "$lib/components/ui/dialog";
  import * as NativeSelect from "$lib/components/ui/native-select";
  import * as RadioGroup from "$lib/components/ui/radio-group";
  import { Button } from "$lib/components/ui/button";
  import { Checkbox } from "$lib/components/ui/checkbox";
  import { Input } from "$lib/components/ui/input";
  import { Label } from "$lib/components/ui/label";
  import { Spinner } from "$lib/components/ui/spinner";
  import FormField from "$lib/components/FormField.svelte";
  import type { FormErrors } from "$lib/form-errors";
  import { submitHandler } from "$lib/form-submit";
  import { toDecimalString, type Minor } from "$lib/money";
  import type { PensionPageData } from "$lib/pension-types";
  import { usePreferences } from "$lib/preferences.svelte";
  import type { Canton, PensionProfile } from "./types";
  import { roundToTen } from "./view";

  let {
    open = $bindable(false),
    profile,
    cantons,
    spending,
  }: {
    open?: boolean;
    profile: PensionProfile;
    cantons: Canton[];
    spending: PensionPageData["spending"];
  } = $props();

  const prefs = usePreferences();
  const uid = $props.id();

  const SOURCES = [
    { value: "amount", label: "I have the official projection" },
    { value: "estimate", label: "Estimate it" },
    { value: "none", label: "None" },
  ];
  const MONTHS = Array.from({ length: 12 }, (_, i) =>
    String(i + 1).padStart(2, "0"),
  );

  let pending = $state(false);
  let errors = $state<NonNullable<FormErrors>>({});
  let month = $state("");
  let year = $state("");
  let canton = $state("");
  let married = $state(false);
  let source = $state("");
  let ahvMonthly = $state("");
  let ahvIncome = $state("");
  let missingYears = $state("");
  let monthlySpending = $state("");

  const amountText = (value: Minor | null) =>
    value === null ? "" : toDecimalString(value);

  $effect(() => {
    if (!open) return;
    untrack(() => {
      errors = {};
      [year = "", month = ""] = profile.birthMonth?.split("-") ?? [];
      canton = profile.canton ?? "";
      married = profile.married ?? false;
      source = profile.ahvSource ?? "";
      ahvMonthly = amountText(profile.ahvMonthly);
      ahvIncome = amountText(profile.ahvIncome);
      missingYears = String(profile.ahvMissingYears);
      monthlySpending = amountText(profile.monthlySpending);
    });
  });

  // Half a birth month is sent as it is, so that the server asks for the rest.
  const birthMonth = $derived(year || month ? `${year.trim()}-${month}` : "");

  /** The own average, unless amounts are hidden. */
  const average = $derived(
    spending && !spending.own && !prefs.blur
      ? toDecimalString(roundToTen(spending.monthly))
      : "",
  );
</script>

<Dialog.Root bind:open>
  <Dialog.Content class="max-h-[90dvh] overflow-y-auto">
    <Dialog.Header>
      <Dialog.Title>You</Dialog.Title>
      <Dialog.Description>
        What the estimate needs besides your certificate.
      </Dialog.Description>
    </Dialog.Header>
    <form
      method="POST"
      action="?/saveProfile"
      class="grid grid-cols-[minmax(0,1fr)] gap-4 [&_[data-slot=native-select-wrapper]]:w-full"
      use:enhance={submitHandler({
        setPending: (v) => (pending = v),
        setErrors: (e) => (errors = e),
        knownFields: [
          "birthMonth",
          "canton",
          "married",
          "ahvSource",
          "ahvMonthly",
          "ahvIncome",
          "ahvMissingYears",
          "monthlySpending",
        ],
        successMessage: "Saved",
        onSuccess: () => (open = false),
      })}
    >
      <fieldset class="grid gap-1.5">
        <legend class="mb-1.5 text-sm font-medium">Birth month</legend>
        <div class="grid grid-cols-[minmax(0,1fr)_6rem] gap-2">
          <NativeSelect.Root
            aria-label="Month of birth"
            bind:value={month}
            aria-invalid={!!errors.birthMonth}
          >
            <NativeSelect.Option value="">Month</NativeSelect.Option>
            {#each MONTHS as m (m)}
              <NativeSelect.Option value={m}>
                {prefs.month(`2000-${m}`, "long", false)}
              </NativeSelect.Option>
            {/each}
          </NativeSelect.Root>
          <Input
            aria-label="Year of birth"
            placeholder="Year"
            inputmode="numeric"
            maxlength={4}
            autocomplete="bday-year"
            class="tabular-nums"
            bind:value={year}
            aria-invalid={!!errors.birthMonth}
          />
        </div>
        <input type="hidden" name="birthMonth" value={birthMonth} />
        {#if errors.birthMonth}
          <p class="text-destructive text-sm" role="alert">
            {errors.birthMonth[0]}
          </p>
        {/if}
      </fieldset>

      <FormField
        label="Canton (optional)"
        for="{uid}-canton"
        errors={errors.canton}
        hint="For the tax when a lump sum or pillar 3a is paid out."
      >
        <NativeSelect.Root
          id="{uid}-canton"
          name="canton"
          bind:value={canton}
          aria-invalid={!!errors.canton}
        >
          <NativeSelect.Option value="">Not filled in</NativeSelect.Option>
          {#each cantons as c (c.code)}
            <NativeSelect.Option value={c.code}>{c.name}</NativeSelect.Option>
          {/each}
        </NativeSelect.Root>
      </FormField>
      <div class="grid gap-1.5">
        <div class="flex min-h-9 items-center gap-2 max-sm:min-h-10">
          <Checkbox id="{uid}-married" bind:checked={married} />
          <Label for="{uid}-married" class="flex-1 self-stretch">
            Married or in a registered partnership
          </Label>
        </div>
        <!-- An unanswered question stays unanswered while the box is left alone. -->
        <input
          type="hidden"
          name="married"
          value={married ? "yes" : profile.married === null ? "" : "no"}
        />
        {#if errors.married}
          <p class="text-destructive text-sm" role="alert">
            {errors.married[0]}
          </p>
        {/if}
      </div>

      <fieldset class="grid gap-2">
        <legend id="{uid}-ahv" class="mb-2 text-sm font-medium">
          AHV pension
        </legend>
        <RadioGroup.Root
          name="ahvSource"
          aria-labelledby="{uid}-ahv"
          class="gap-0"
          bind:value={source}
        >
          {#each SOURCES as s (s.value)}
            <div class="flex min-h-9 items-center gap-2 max-sm:min-h-10">
              <RadioGroup.Item value={s.value} id="{uid}-{s.value}" />
              <Label for="{uid}-{s.value}" class="flex-1 self-stretch">
                {s.label}
              </Label>
            </div>
          {/each}
        </RadioGroup.Root>
        {#if errors.ahvSource}
          <p class="text-destructive text-sm" role="alert">
            {errors.ahvSource[0]}
          </p>
        {/if}
        <p class="text-muted-foreground text-xs">
          The compensation office makes an official projection, usually free of
          charge. The two AHV pensions of a married couple are capped together.
        </p>
      </fieldset>

      {#if source === "amount"}
        <FormField
          label="AHV pension a month at 65"
          for="{uid}-monthly"
          errors={errors.ahvMonthly}
          hint="Without the 13th pension."
        >
          <Input
            id="{uid}-monthly"
            name="ahvMonthly"
            required
            inputmode="decimal"
            class="tabular-nums"
            bind:value={ahvMonthly}
            aria-invalid={!!errors.ahvMonthly}
          />
        </FormField>
      {:else if source === "estimate"}
        <FormField
          label="Average yearly income"
          for="{uid}-income"
          errors={errors.ahvIncome}
          hint="Over your working life. A rough estimate: income splitting, child-raising credits and revaluation are not included."
        >
          <Input
            id="{uid}-income"
            name="ahvIncome"
            required
            inputmode="decimal"
            class="tabular-nums"
            bind:value={ahvIncome}
            aria-invalid={!!errors.ahvIncome}
          />
        </FormField>
        <FormField
          label="Missing contribution years (optional)"
          for="{uid}-years"
          errors={errors.ahvMissingYears}
        >
          <Input
            id="{uid}-years"
            name="ahvMissingYears"
            inputmode="numeric"
            maxlength={2}
            class="tabular-nums"
            bind:value={missingYears}
            aria-invalid={!!errors.ahvMissingYears}
          />
        </FormField>
      {/if}

      <FormField
        label="Monthly spending (optional)"
        for="{uid}-spending"
        errors={errors.monthlySpending}
        hint={spending === null
          ? "What you expect to spend a month in retirement."
          : "What you expect to spend a month in retirement. Leave empty to use your own average."}
      >
        <Input
          id="{uid}-spending"
          name="monthlySpending"
          inputmode="decimal"
          class="tabular-nums"
          placeholder={average}
          bind:value={monthlySpending}
          aria-invalid={!!errors.monthlySpending}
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
          Save
        </Button>
      </Dialog.Footer>
    </form>
  </Dialog.Content>
</Dialog.Root>
