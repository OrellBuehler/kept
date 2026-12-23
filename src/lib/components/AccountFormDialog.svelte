<script lang="ts">
  import FoldChevron from "$lib/components/app/fold-chevron.svelte";
  import { deserialize, enhance, type SubmitFunction } from "$app/forms";
  import { resolve } from "$app/paths";
  import { goto } from "$app/navigation";
  import { toast } from "svelte-sonner";
  import { tick, untrack } from "svelte";
  import * as Dialog from "$lib/components/ui/dialog";
  import * as AlertDialog from "$lib/components/ui/alert-dialog";
  import * as Select from "$lib/components/ui/select";
  import { Button, buttonVariants } from "$lib/components/ui/button";
  import { Checkbox } from "$lib/components/ui/checkbox";
  import { Input } from "$lib/components/ui/input";
  import { Label } from "$lib/components/ui/label";
  import { Spinner } from "$lib/components/ui/spinner";
  import FormField from "$lib/components/FormField.svelte";
  import {
    ACCOUNT_TYPES,
    isSpendingAccount,
    LOAN_ACCOUNT_TYPES,
    NOTICE_ACCOUNT_TYPES,
    WITHDRAWAL_PERIODS,
    type AccountType,
    type WithdrawalPeriod,
  } from "$lib/ledger-types";
  import { ACCOUNT_TYPE_LABELS, COMMON_CURRENCIES } from "$lib/account-types";
  import { minorToInput, minorToSignedInput } from "$lib/amount-input";
  import type { FormErrors } from "$lib/form-errors";
  import { failureMessage, submitHandler } from "$lib/form-submit";
  import { FULL_SHARE_BPS, shareToInput, type Minor } from "$lib/money";
  import { usePreferences } from "$lib/preferences.svelte";

  interface EditableAccount {
    institution: { id: string } | null;
    name: string;
    type: AccountType;
    currency: string;
    iban: string | null;
    contractNumber?: string | null;
    depositIban?: string | null;
    openingBalance: Minor;
    openingDate: string | null;
    shareBps: number;
    sharedWith: string | null;
    websiteUrl?: string | null;
    noticeMonths: number | null;
    freeWithdrawal: Minor | null;
    freeWithdrawalPeriod: WithdrawalPeriod | null;
    fillFromTransfers?: boolean;
    tradesMoveCash?: boolean;
  }

  const prefs = usePreferences();

  let {
    open = $bindable(false),
    action,
    institutions,
    account = null,
    currencyLocked = false,
    defaultInstitutionId = "",
    mirrorCount = null,
    hasPortfolios = false,
    hasTrades = false,
  }: {
    open?: boolean;
    action: string;
    institutions: { id: string; name: string }[];
    account?: EditableAccount | null;
    /** The account already has data, so its currency can no longer change. */
    currencyLocked?: boolean;
    defaultInstitutionId?: string;
    /** Mirrored transactions on the account, for the confirm when filling is turned off; null when unknown. */
    mirrorCount?: number | null;
    /** Accounts with portfolios cannot be filled from transfers. */
    hasPortfolios?: boolean;
    /** Accounts with trades can make trades move cash whatever their type. */
    hasTrades?: boolean;
  } = $props();

  const NEW_INSTITUTION = "__new__";
  /** Fields folded under "More options"; an error in one of them opens it. */
  const MORE_FIELDS = [
    "iban",
    "contractNumber",
    "depositIban",
    "share",
    "sharedWith",
    "websiteUrl",
    "noticeMonths",
    "freeWithdrawal",
    "freeWithdrawalPeriod",
    "fillFromTransfers",
    "tradesMoveCash",
  ];

  const uid = $props.id();
  const editing = $derived(account !== null);
  let pending = $state(false);
  let errors = $state<NonNullable<FormErrors>>({});
  let institutionId = $state("");
  let type = $state<AccountType>("current");
  let period = $state<WithdrawalPeriod | "">("");
  let fill = $state(false);
  let tradesCash = $state(false);
  let form = $state<HTMLFormElement | null>(null);
  let confirmOffOpen = $state(false);
  /** The user agreed that saving deletes the mirrors; posted so the server accepts it. */
  let confirmedOff = $state(false);
  let moreOpen = $state(false);
  let institutionName = $state("");
  /** Added from this dialog and not yet part of the page data. */
  let added = $state<{ id: string; name: string }[]>([]);

  $effect(() => {
    if (!open) return;
    untrack(() => {
      errors = {};
      institutionId = account
        ? (account.institution?.id ?? "")
        : defaultInstitutionId;
      type = account?.type ?? "current";
      period = account?.freeWithdrawalPeriod ?? "";
      fill = account?.fillFromTransfers ?? false;
      tradesCash = account?.tradesMoveCash ?? false;
      confirmOffOpen = false;
      confirmedOff = false;
      institutionName = "";
      moreOpen =
        account !== null &&
        !!(
          account.iban ||
          account.depositIban ||
          account.contractNumber ||
          account.sharedWith ||
          account.websiteUrl ||
          account.shareBps < FULL_SHARE_BPS ||
          account.noticeMonths !== null ||
          account.freeWithdrawal !== null ||
          account.fillFromTransfers ||
          account.tradesMoveCash
        );
    });
  });

  $effect(() => {
    if (MORE_FIELDS.some((field) => errors[field]?.length)) moreOpen = true;
  });

  const is3a = $derived(type === "pillar_3a");
  const hasNotice = $derived(NOTICE_ACCOUNT_TYPES.includes(type));

  /** A mortgage or loan takes what is owed; the server stores it as negative. */
  const debt = $derived(LOAN_ACCOUNT_TYPES.includes(type));
  const openingValue = $derived(
    !account || account.openingBalance === 0
      ? ""
      : (debt ? minorToInput : minorToSignedInput)(
          account.openingBalance,
          account.currency,
        ),
  );
  const openingHint = $derived(
    debt
      ? account && account.openingBalance > 0
        ? "This amount counts as money you have. Type it with a minus sign to count it as owed."
        : "Optional. What you owed on that date."
      : type === "property"
        ? "Optional. What the property was worth on that date."
        : "Optional. What the account held before your first statement; use a minus for debt.",
  );

  const showFill = $derived(!is3a && !hasPortfolios);
  const showTradesCash = $derived(type === "investment" || hasTrades);
  const fillOn = $derived(showFill && fill);
  const tradesCashOn = $derived(showTradesCash && tradesCash);
  /** Saving would delete the account's mirrors. */
  const turningOff = $derived(
    editing &&
      account?.fillFromTransfers === true &&
      !fillOn &&
      mirrorCount !== 0,
  );

  const options = $derived([
    ...institutions,
    ...added.filter((a) => !institutions.some((i) => i.id === a.id)),
  ]);
  const askName = $derived(
    options.length === 0 || institutionId === NEW_INSTITUTION,
  );
  const institutionLabel = $derived(
    institutionId === NEW_INSTITUTION
      ? "New bank or provider"
      : (options.find((i) => i.id === institutionId)?.name ?? "None"),
  );

  async function createInstitution(name: string) {
    const body = new FormData();
    body.set("name", name);
    try {
      const response = await fetch(
        `${resolve("/(app)/accounts")}?/createInstitution`,
        { method: "POST", headers: { "x-sveltekit-action": "true" }, body },
      );
      const result = deserialize(await response.text());
      if (result.type === "success" && typeof result.data?.id === "string") {
        return result.data.id;
      }
      errors = {
        institutionName: [
          failureMessage(result, "Could not add the bank or provider."),
        ],
      };
    } catch (err) {
      console.error("could not add the bank or provider", err);
      errors = {
        institutionName: [
          "Could not add the bank or provider. Please try again.",
        ],
      };
    }
    return null;
  }

  function offerImport(data: Record<string, unknown> | undefined) {
    const id = data?.id;
    toast.success("Account added", {
      duration: 10_000,
      action:
        typeof id === "string" && isSpendingAccount(type)
          ? {
              label: "Import statement",
              onClick: () => goto(resolve(`/(app)/import?account=${id}`)),
            }
          : undefined,
    });
  }

  const save = (input: Parameters<SubmitFunction>[0]) =>
    submitHandler({
      setPending: (v) => {
        pending = v;
        if (!v) confirmedOff = false;
      },
      setErrors: (e) => (errors = e),
      knownFields: [
        "name",
        "type",
        "institutionId",
        "currency",
        "openingBalance",
        "openingDate",
        ...MORE_FIELDS,
      ],
      successMessage: account ? "Account updated" : undefined,
      onSuccess: () => (open = false),
      onSuccessData: account ? undefined : offerImport,
    })(input);

  // A new institution is added first, so that one dialog is enough.
  const submit: SubmitFunction = async (input) => {
    const name = institutionName.trim();
    if (askName && name !== "") {
      let id = options.find(
        (i) => i.name.toLowerCase() === name.toLowerCase(),
      )?.id;
      if (!id) {
        pending = true;
        errors = {};
        const created = await createInstitution(name);
        if (created === null) {
          pending = false;
          confirmedOff = false;
          input.cancel();
          return;
        }
        added.push({ id: created, name });
        id = created;
      }
      institutionId = id;
      institutionName = "";
      input.formData.set("institutionId", id);
    } else if (institutionId === NEW_INSTITUTION) {
      errors = { institutionName: ["Enter a name, or choose “None”."] };
      input.cancel();
      return;
    }
    return save(input);
  };
</script>

<Dialog.Root bind:open>
  <Dialog.Content class="max-h-[90dvh] overflow-y-auto">
    <Dialog.Header>
      <Dialog.Title>{editing ? "Edit account" : "Add account"}</Dialog.Title>
      <Dialog.Description>
        {editing
          ? "Change the details of this account."
          : "Then import statements into it."}
      </Dialog.Description>
    </Dialog.Header>
    <form
      method="POST"
      {action}
      class="grid gap-4"
      bind:this={form}
      use:enhance={submit}
    >
      <input type="hidden" name="institutionId" value={institutionId} />
      <input type="hidden" name="type" value={type} />
      <input type="hidden" name="fillFromTransfersField" value="1" />
      {#if turningOff && confirmedOff}
        <input type="hidden" name="confirmRemoveMirrors" value="1" />
      {/if}
      {#if hasNotice}
        <input type="hidden" name="freeWithdrawalPeriod" value={period} />
      {/if}

      <FormField label="Name" for="{uid}-name" errors={errors.name}>
        <Input
          id="{uid}-name"
          name="name"
          required
          maxlength={80}
          placeholder="Everyday account"
          value={account?.name ?? ""}
          aria-invalid={!!errors.name}
        />
      </FormField>

      <div class="grid gap-4 sm:grid-cols-2">
        <FormField label="Type" for="{uid}-type" errors={errors.type}>
          <Select.Root type="single" bind:value={type}>
            <Select.Trigger id="{uid}-type" aria-label="Type" class="w-full">
              {ACCOUNT_TYPE_LABELS[type]}
            </Select.Trigger>
            <Select.Content>
              {#each ACCOUNT_TYPES as t (t)}
                <Select.Item value={t} label={ACCOUNT_TYPE_LABELS[t]}>
                  {ACCOUNT_TYPE_LABELS[t]}
                </Select.Item>
              {/each}
            </Select.Content>
          </Select.Root>
        </FormField>
        {#if options.length > 0}
          <FormField
            label="Bank or provider"
            for="{uid}-institution"
            errors={errors.institutionId}
          >
            <Select.Root type="single" bind:value={institutionId}>
              <Select.Trigger
                id="{uid}-institution"
                aria-label="Bank or provider"
                class="data-[placeholder]:text-foreground w-full"
              >
                <span class="truncate">{institutionLabel}</span>
              </Select.Trigger>
              <Select.Content>
                <Select.Item value="" label="None">None</Select.Item>
                {#each options as inst (inst.id)}
                  <Select.Item value={inst.id} label={inst.name}>
                    {inst.name}
                  </Select.Item>
                {/each}
                <Select.Item
                  value={NEW_INSTITUTION}
                  label="New bank or provider"
                >
                  New bank or provider…
                </Select.Item>
              </Select.Content>
            </Select.Root>
          </FormField>
        {/if}
        {#if askName}
          <FormField
            label={options.length === 0
              ? "Bank or provider (optional)"
              : "Name of the new bank or provider"}
            for="{uid}-institution-name"
            errors={errors.institutionName ??
              (options.length === 0 ? errors.institutionId : undefined)}
            class={options.length === 0 ? undefined : "sm:col-span-2"}
          >
            <Input
              id="{uid}-institution-name"
              maxlength={80}
              placeholder="Example Bank"
              bind:value={institutionName}
              aria-invalid={!!errors.institutionName}
            />
          </FormField>
        {/if}
      </div>

      <div
        class="grid grid-cols-[6rem_minmax(0,1fr)] gap-4 sm:grid-cols-[6rem_minmax(0,1fr)_minmax(0,1fr)]"
      >
        <FormField
          label="Currency"
          for="{uid}-currency"
          errors={errors.currency}
        >
          {#if currencyLocked}
            <input type="hidden" name="currency" value={account?.currency} />
          {/if}
          <Input
            id="{uid}-currency"
            name={currencyLocked ? undefined : "currency"}
            list="{uid}-currencies"
            required
            maxlength={3}
            minlength={3}
            autocapitalize="characters"
            autocomplete="off"
            class="font-mono uppercase"
            value={account?.currency ?? prefs.defaultCurrency}
            disabled={currencyLocked}
            aria-invalid={!!errors.currency}
          />
          <datalist id="{uid}-currencies">
            {#each COMMON_CURRENCIES as c (c)}
              <option value={c}></option>
            {/each}
          </datalist>
        </FormField>
        <FormField
          label={debt ? "Amount owed" : "Starting balance"}
          for="{uid}-opening-balance"
          errors={errors.openingBalance}
        >
          <Input
            id="{uid}-opening-balance"
            name="openingBalance"
            inputmode="decimal"
            autocomplete="off"
            class="tabular-nums"
            placeholder="0.00"
            value={openingValue}
            aria-invalid={!!errors.openingBalance}
          />
        </FormField>
        <FormField
          label="On date"
          for="{uid}-opening-date"
          errors={errors.openingDate}
          class="col-span-2 sm:col-span-1"
        >
          <Input
            id="{uid}-opening-date"
            name="openingDate"
            type="date"
            value={account?.openingDate ?? ""}
            aria-invalid={!!errors.openingDate}
          />
        </FormField>
        <p class="text-muted-foreground col-span-full -mt-2 text-xs">
          {openingHint}{currencyLocked
            ? " The currency is fixed because the account already has data."
            : ""}
        </p>
      </div>

      <!-- Native, so the folded fields are still part of the form. -->
      <details
        class="rounded-lg border"
        bind:open={moreOpen}
        oninvalidcapture={() => (moreOpen = true)}
      >
        <summary
          class="focus-visible:ring-ring/50 flex min-h-11 cursor-pointer list-none items-center gap-2 rounded-lg px-3 py-2 outline-none focus-visible:ring-[3px] [&::-webkit-details-marker]:hidden"
        >
          <FoldChevron />
          <span class="grid">
            <span class="text-sm font-medium">More options</span>
            <span class="text-muted-foreground text-xs">
              IBAN, sharing, website{hasNotice ? ", notice period" : ""}
            </span>
          </span>
        </summary>
        <div class="grid gap-4 px-3 pt-2 pb-3">
          <FormField
            label="IBAN (optional)"
            for="{uid}-iban"
            errors={errors.iban}
          >
            <Input
              id="{uid}-iban"
              name="iban"
              class="font-mono"
              autocomplete="off"
              placeholder="Spaces are fine"
              value={account?.iban ?? ""}
              aria-invalid={!!errors.iban}
            />
          </FormField>

          {#if is3a}
            <div class="grid gap-4 sm:grid-cols-2">
              <FormField
                label="Contract number (optional)"
                for="{uid}-contract"
                errors={errors.contractNumber}
              >
                <Input
                  id="{uid}-contract"
                  name="contractNumber"
                  class="font-mono"
                  maxlength={60}
                  autocomplete="off"
                  value={account?.contractNumber ?? ""}
                  aria-invalid={!!errors.contractNumber}
                />
              </FormField>
              <FormField
                label="Deposit IBAN (QR-IBAN)"
                for="{uid}-deposit-iban"
                errors={errors.depositIban}
                hint="Where you pay contributions into."
              >
                <Input
                  id="{uid}-deposit-iban"
                  name="depositIban"
                  class="font-mono"
                  autocomplete="off"
                  value={account?.depositIban ?? ""}
                  aria-invalid={!!errors.depositIban}
                />
              </FormField>
            </div>
          {:else}
            <input type="hidden" name="depositIbanField" value="1" />
            <FormField
              label="Top-up IBAN (optional)"
              for="{uid}-deposit-iban"
              errors={errors.depositIban}
              hint="For cards and wallets without their own IBAN: where you send money to top up."
            >
              <Input
                id="{uid}-deposit-iban"
                name="depositIban"
                class="font-mono"
                autocomplete="off"
                placeholder="Spaces are fine"
                value={account?.depositIban ?? ""}
                aria-invalid={!!errors.depositIban}
              />
            </FormField>
            <div class="grid gap-4 sm:grid-cols-2">
              <FormField
                label="My share (%)"
                for="{uid}-share"
                errors={errors.share}
                hint="Below 100 if you co-own the account."
              >
                <Input
                  id="{uid}-share"
                  name="share"
                  inputmode="decimal"
                  autocomplete="off"
                  class="tabular-nums"
                  placeholder="100"
                  value={account ? shareToInput(account.shareBps) : "100"}
                  aria-invalid={!!errors.share}
                />
              </FormField>
              <FormField
                label="Shared with (optional)"
                for="{uid}-shared-with"
                errors={errors.sharedWith}
                hint="A label, e.g. a first name."
              >
                <Input
                  id="{uid}-shared-with"
                  name="sharedWith"
                  maxlength={80}
                  autocomplete="off"
                  value={account?.sharedWith ?? ""}
                  aria-invalid={!!errors.sharedWith}
                />
              </FormField>
            </div>
          {/if}

          <FormField
            label="Website (optional)"
            for="{uid}-website"
            errors={errors.websiteUrl}
            hint="Where you log in. Empty uses the bank's or provider's website."
          >
            <Input
              id="{uid}-website"
              name="websiteUrl"
              type="url"
              maxlength={300}
              placeholder="https://www.example.com"
              autocomplete="off"
              value={account?.websiteUrl ?? ""}
              aria-invalid={!!errors.websiteUrl}
            />
          </FormField>

          {#if hasNotice}
            <div
              role="group"
              aria-labelledby="{uid}-withdrawal"
              class="grid gap-3"
            >
              <p id="{uid}-withdrawal" class="text-sm font-medium">
                Notice period
              </p>
              <div class="grid gap-4 sm:grid-cols-3">
                <FormField
                  label="Months"
                  for="{uid}-notice"
                  errors={errors.noticeMonths}
                >
                  <Input
                    id="{uid}-notice"
                    name="noticeMonths"
                    type="number"
                    inputmode="numeric"
                    min={1}
                    max={60}
                    step={1}
                    autocomplete="off"
                    class="tabular-nums"
                    value={account?.noticeMonths ?? ""}
                    aria-invalid={!!errors.noticeMonths}
                  />
                </FormField>
                <FormField
                  label="Free withdrawal"
                  for="{uid}-free"
                  errors={errors.freeWithdrawal}
                >
                  <Input
                    id="{uid}-free"
                    name="freeWithdrawal"
                    inputmode="decimal"
                    autocomplete="off"
                    class="tabular-nums"
                    value={account?.freeWithdrawal != null
                      ? minorToSignedInput(
                          account.freeWithdrawal,
                          account.currency,
                        )
                      : ""}
                    aria-invalid={!!errors.freeWithdrawal}
                  />
                </FormField>
                <FormField
                  label="Per"
                  for="{uid}-period"
                  errors={errors.freeWithdrawalPeriod}
                >
                  <Select.Root type="single" bind:value={period}>
                    <Select.Trigger
                      id="{uid}-period"
                      aria-label="Free withdrawal period"
                      class="w-full"
                    >
                      {period === ""
                        ? "None"
                        : period === "month"
                          ? "Month"
                          : "Year"}
                    </Select.Trigger>
                    <Select.Content>
                      <Select.Item value="" label="None">None</Select.Item>
                      {#each WITHDRAWAL_PERIODS as p (p)}
                        <Select.Item
                          value={p}
                          label={p === "month" ? "Month" : "Year"}
                        >
                          {p === "month" ? "Month" : "Year"}
                        </Select.Item>
                      {/each}
                    </Select.Content>
                  </Select.Root>
                </FormField>
              </div>
              <p class="text-muted-foreground -mt-1 text-xs">
                Leave empty if you can withdraw at any time. The free amount is
                what you can take out per month or year without notice.
              </p>
            </div>
          {/if}

          {#if showFill}
            {#if fillOn}
              <input type="hidden" name="fillFromTransfers" value="on" />
            {/if}
            <div class="flex items-start gap-3">
              <Checkbox
                id="{uid}-fill"
                class="mt-0.5"
                bind:checked={fill}
                aria-describedby="{uid}-fill-hint"
              />
              <div class="grid gap-1">
                <Label for="{uid}-fill" class="leading-snug">
                  Fill from transfers in my other accounts
                </Label>
                <p id="{uid}-fill-hint" class="text-muted-foreground text-xs">
                  For accounts without statements. Kept adds the other side of
                  each transfer to or from this account's IBAN.
                </p>
                {#if errors.fillFromTransfers?.length}
                  <p class="text-destructive text-sm" role="alert">
                    {errors.fillFromTransfers[0]}
                  </p>
                {/if}
              </div>
            </div>
          {/if}
          {#if showTradesCash}
            {#if tradesCashOn}
              <input type="hidden" name="tradesMoveCash" value="on" />
            {/if}
            <div class="flex items-start gap-3">
              <Checkbox
                id="{uid}-trades-cash"
                class="mt-0.5"
                bind:checked={tradesCash}
                aria-describedby="{uid}-trades-cash-hint"
              />
              <div class="grid gap-1">
                <Label for="{uid}-trades-cash" class="leading-snug">
                  Trades move cash
                </Label>
                <p
                  id="{uid}-trades-cash-hint"
                  class="text-muted-foreground text-xs"
                >
                  Buys lower and sells raise the cash balance. Use it without
                  broker statements.
                </p>
                {#if errors.tradesMoveCash?.length}
                  <p class="text-destructive text-sm" role="alert">
                    {errors.tradesMoveCash[0]}
                  </p>
                {/if}
              </div>
            </div>
          {/if}
        </div>
      </details>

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
        <Button
          type={turningOff ? "button" : "submit"}
          disabled={pending}
          onclick={turningOff ? () => (confirmOffOpen = true) : undefined}
        >
          {#if pending}<Spinner />{/if}
          {editing ? "Save" : "Add account"}
        </Button>
      </Dialog.Footer>
    </form>
  </Dialog.Content>
</Dialog.Root>

<AlertDialog.Root bind:open={confirmOffOpen}>
  <AlertDialog.Content>
    <AlertDialog.Header>
      <AlertDialog.Title>Stop filling this account?</AlertDialog.Title>
      <AlertDialog.Description>
        {#if mirrorCount === null}
          The payments Kept added from transfers in your other accounts are
          deleted, and the balance is recalculated.
        {:else}
          The {mirrorCount === 1 ? "payment" : `${mirrorCount} payments`} Kept added
          from transfers in your other accounts {mirrorCount === 1
            ? "is"
            : "are"} deleted, and the balance is recalculated.
        {/if}
        Imported payments and ones you added stay. Turn the setting on again to bring
        them back.
      </AlertDialog.Description>
    </AlertDialog.Header>
    <AlertDialog.Footer>
      <AlertDialog.Cancel type="button">Keep filling</AlertDialog.Cancel>
      <AlertDialog.Action
        class={buttonVariants({ variant: "destructive" })}
        onclick={async () => {
          confirmOffOpen = false;
          confirmedOff = true;
          await tick();
          form?.requestSubmit();
        }}
      >
        Delete them and save
      </AlertDialog.Action>
    </AlertDialog.Footer>
  </AlertDialog.Content>
</AlertDialog.Root>
