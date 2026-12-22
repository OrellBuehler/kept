<script lang="ts">
  import { enhance } from "$app/forms";
  import { resolve } from "$app/paths";
  import { untrack } from "svelte";
  import ChevronDownIcon from "@lucide/svelte/icons/chevron-down";
  import CircleAlertIcon from "@lucide/svelte/icons/circle-alert";
  import type { CsvMappingProfileInput } from "$lib/server/importers/mapping";
  import * as Alert from "$lib/components/ui/alert";
  import { Button } from "$lib/components/ui/button";
  import { Checkbox } from "$lib/components/ui/checkbox";
  import { Input } from "$lib/components/ui/input";
  import { Label } from "$lib/components/ui/label";
  import { NativeSelect } from "$lib/components/ui/native-select";
  import * as RadioGroup from "$lib/components/ui/radio-group";
  import { Spinner } from "$lib/components/ui/spinner";
  import * as Table from "$lib/components/ui/table";
  import Amount from "$lib/components/Amount.svelte";
  import FormField from "$lib/components/FormField.svelte";
  import PageHeader from "$lib/components/app/page-header.svelte";
  import ColumnSelect from "$lib/components/import/ColumnSelect.svelte";
  import {
    answerGap,
    dateFormatFor,
    findColumnGaps,
    gapConsequence,
    gapMessage,
    looksLikeData,
    MODE_COLUMNS,
    numberMarksFor,
    SINGLE_FIELDS,
    toPositions,
    usesField,
    type AmountMode,
    type Choices,
    type ColumnField,
    type ColumnGap,
    type SingleField,
  } from "$lib/components/import/column-setup";

  import { submitHandler } from "$lib/form-submit";
  import { DATE_FORMATS, DELIMITERS, ENCODINGS } from "$lib/import-constants";
  import { plural } from "$lib/import-ui";
  import { minor, type Minor } from "$lib/money";
  import { cn } from "$lib/utils";
  import { paymentTitle } from "../../../payments/payment-rows";
  import type { PageProps } from "./$types";
  import { usePreferences } from "$lib/preferences.svelte";

  const prefs = usePreferences();

  let { data, form }: PageProps = $props();

  const DELIMITER_LABELS: Record<(typeof DELIMITERS)[number], string> = {
    auto: "Detect automatically",
    ",": "Comma ( , )",
    ";": "Semicolon ( ; )",
    "\t": "Tab",
    "|": "Pipe ( | )",
  };
  const ENCODING_LABELS: Record<(typeof ENCODINGS)[number], string> = {
    auto: "Detect automatically",
    "utf-8": "UTF-8",
    "utf-16le": "UTF-16 LE",
    "windows-1252": "Windows-1252",
    "iso-8859-1": "ISO-8859-1",
  };
  const THOUSANDS = [
    ["", "None"],
    ["'", "Apostrophe ( ' )"],
    [",", "Comma ( , )"],
    [".", "Period ( . )"],
    [" ", "Space"],
  ] as const;
  const MODES: [AmountMode, string][] = [
    ["single", "One column"],
    ["single_with_indicator", "One column, and another says in or out"],
    ["split", "Two columns: money in and money out"],
  ];
  const DEFAULT_CREDIT = ["CRDT", "Credit", "CR", "C"];
  const DEFAULT_DEBIT = ["DBIT", "Debit", "DR", "D"];

  const text = (v: unknown) => (v === undefined || v === null ? "" : String(v));
  const asList = (v: unknown): string[] =>
    v === undefined || v === null || v === ""
      ? []
      : (Array.isArray(v) ? v : [v]).map(String);

  function uiFrom(draft: CsvMappingProfileInput) {
    const columns = (draft.columns ?? {}) as Record<string, unknown>;
    return {
      delimiter: draft.delimiter ?? "auto",
      encoding: draft.encoding ?? "auto",
      headerRow: (draft.headerRow ?? 1) as number | null,
      skipFooterRows: (draft.skipFooterRows ?? 0) as number | null,
      dateFormat: draft.dateFormat ?? "YYYY-MM-DD",
      decimalSeparator: draft.decimalSeparator ?? ".",
      thousandsSeparator: draft.thousandsSeparator ?? "",
      amountMode: draft.amountMode,
      invertSign: draft.invertSign ?? false,
      creditValues: (draft.indicatorCreditValues ?? DEFAULT_CREDIT).join(", "),
      debitValues: (draft.indicatorDebitValues ?? DEFAULT_DEBIT).join(", "),
      defaultCurrency: draft.defaultCurrency ?? "",
      columns: Object.fromEntries(
        SINGLE_FIELDS.map((k) => [k, text(columns[k])]),
      ) as Record<SingleField, string>,
      description: asList(columns.description),
    };
  }

  // The draft only supplies the initial state; later edits live in `ui`.
  let base = untrack(() =>
    $state.snapshot(data.draft),
  ) as CsvMappingProfileInput;
  let baseColumns = (base.columns ?? {}) as Record<string, unknown>;
  let ui = $state(uiFrom(base));

  let copyFrom = $state("");
  const copyable = $derived(
    data.otherProfiles.find((p) => p.accountId === copyFrom),
  );

  function applyCopy() {
    if (!copyable) return;
    base = {
      ...$state.snapshot(copyable.profile),
      defaultCurrency: data.account.currency,
    } as CsvMappingProfileInput;
    baseColumns = (base.columns ?? {}) as Record<string, unknown>;
    ui = uiFrom(base);
    profileName = copyable.name;
    saveErrors = {};
    copyFrom = "";
    copied = true;
    forgetAnswers();
  }

  const splitValues = (s: string) =>
    s
      .split(/[,;]/)
      .map((v) => v.trim())
      .filter((v) => v !== "");

  function toDraft(): CsvMappingProfileInput {
    const columns: Record<string, unknown> = { ...baseColumns };
    for (const k of SINGLE_FIELDS) {
      if (usesField(k, ui.amountMode) && ui.columns[k] !== "") {
        columns[k] = ui.columns[k];
      } else {
        delete columns[k];
      }
    }
    // The two only work as a pair.
    if (!columns.originalAmount || !columns.originalCurrency) {
      delete columns.originalAmount;
      delete columns.originalCurrency;
    }
    if (ui.description.length > 0) columns.description = [...ui.description];
    else delete columns.description;

    const draft: Record<string, unknown> = {
      ...base,
      delimiter: ui.delimiter,
      encoding: ui.encoding,
      headerRow: ui.headerRow ?? 1,
      skipFooterRows: ui.skipFooterRows ?? 0,
      dateFormat: ui.dateFormat,
      decimalSeparator: ui.decimalSeparator,
      thousandsSeparator: ui.thousandsSeparator,
      amountMode: ui.amountMode,
      invertSign: ui.invertSign,
      columns,
    };
    const credit = splitValues(ui.creditValues);
    const debit = splitValues(ui.debitValues);
    if (ui.amountMode === "single_with_indicator") {
      if (credit.length > 0) draft.indicatorCreditValues = credit;
      else delete draft.indicatorCreditValues;
      if (debit.length > 0) draft.indicatorDebitValues = debit;
      else delete draft.indicatorDebitValues;
    } else {
      delete draft.indicatorCreditValues;
      delete draft.indicatorDebitValues;
    }
    if (ui.defaultCurrency.trim() !== "") {
      draft.defaultCurrency = ui.defaultCurrency.trim();
    } else {
      delete draft.defaultCurrency;
    }
    return draft as unknown as CsvMappingProfileInput;
  }

  const profileJson = $derived(JSON.stringify(toDraft()));

  let result = $state(untrack(() => data));
  let loading = $state(false);
  let previewError = $state<string | null>(null);
  let saving = $state(false);
  let saveErrors = $state<Record<string, string[]>>(
    untrack(() => form?.errors ?? {}),
  );
  const defaultName = untrack(() => `${data.account.name} export`);
  let profileName = $state(
    untrack(
      () =>
        (form?.values?.name as string | undefined) ??
        data.savedName ??
        defaultName,
    ),
  );

  let lastSent = untrack(() => profileJson);
  let timer: ReturnType<typeof setTimeout> | undefined;
  let controller: AbortController | undefined;

  async function refresh(json: string) {
    controller?.abort();
    const mine = new AbortController();
    controller = mine;
    try {
      const response = await fetch(
        resolve("/api/imports/[pendingId]/preview", {
          pendingId: data.pendingId,
        }),
        {
          method: "POST",
          headers: { "content-type": "application/json" },
          body: `{"profile":${json}}`,
          signal: mine.signal,
        },
      );
      if (!response.ok) {
        previewError =
          response.status >= 500
            ? "The preview failed on the server. Try again in a moment."
            : `The preview request was rejected (${response.status}). Reload the page and try again.`;
        return;
      }
      let body: typeof result;
      try {
        body = await response.json();
      } catch (err) {
        if (!(err instanceof SyntaxError)) throw err;
        console.error("mapping preview returned a non-JSON response", err);
        previewError =
          "The server sent an unexpected response. Reload the page and try again.";
        return;
      }
      result = body;
      previewError = null;
    } catch (err) {
      if (err instanceof DOMException && err.name === "AbortError") return;
      console.error("mapping preview failed", err);
      previewError = "Could not reach the server. Check your connection.";
    } finally {
      if (controller === mine && json === lastSent) loading = false;
    }
  }

  $effect(() => {
    const json = profileJson;
    if (json === lastSent) return;
    lastSent = json;
    loading = true;
    clearTimeout(timer);
    timer = setTimeout(() => void refresh(json), 300);
  });

  $effect(() => () => {
    clearTimeout(timer);
    controller?.abort();
  });

  const byIndex = $derived(ui.headerRow === 0);
  const detected = $derived(result.detected);
  const colKey = (c: { index: number; name: string }) =>
    byIndex ? String(c.index) : c.name;
  const isXlsx = $derived(data.format === "xlsx");
  const modeCols = $derived(MODE_COLUMNS[ui.amountMode]);
  const headerInvalid = $derived(
    ui.headerRow === null ||
      ui.headerRow < 0 ||
      !Number.isInteger(ui.headerRow),
  );
  const footerInvalid = $derived(
    ui.skipFooterRows === null ||
      ui.skipFooterRows < 0 ||
      !Number.isInteger(ui.skipFooterRows),
  );
  const badRows = $derived(result.preview.filter((r) => r.error));
  const readRows = $derived(
    result.preview.flatMap((r) => (r.transaction ? [r.transaction] : [])),
  );
  const example = $derived(
    readRows.find((t) => t.amount !== 0) ?? readRows[0] ?? null,
  );
  const others = $derived(readRows.filter((t) => t !== example).slice(0, 3));
  // Flip the amounts at once while the server is still reading the file again.
  const flipped = $derived(
    result.profile !== null && result.profile.invertSign !== ui.invertSign,
  );
  const shown = (amount: Minor) => (flipped ? minor(-amount) : amount);
  const direction = $derived(
    example && example.amount !== 0
      ? shown(example.amount) < 0
        ? "out"
        : "in"
      : null,
  );

  function setDirection(next: string) {
    if (direction && next !== direction) ui.invertSign = !ui.invertSign;
  }

  const gapsIn = (context: typeof data) =>
    findColumnGaps(
      (context.draft.columns ?? {}) as Record<string, unknown>,
      context.detected,
      {
        byIndex: context.draft.headerRow === 0,
        amountMode: context.draft.amountMode ?? "single",
      },
    );
  // Columns the setup names and the file does not have. Nothing is dropped on its own:
  // each one stays until the user picks another or says it is not in the file.
  const gaps = $derived(gapsIn(result));
  let answered = $state<Record<string, { gap: ColumnGap; choice: string }>>({});
  let copied = $state(false);
  const NOT_IN_FILE = "__none__";
  const UNANSWERED = "__open__";
  const FIELD_ORDER: ColumnField[] = [...SINGLE_FIELDS, "description"];

  const gapRows = $derived.by(() => {
    const open = new Map(gaps.map((g) => [g.id, g]));
    const ids = [...new Set([...Object.keys(answered), ...open.keys()])];
    return ids
      .map((id) => {
        const done = answered[id];
        const now = open.get(id);
        return done && (!now || now.column === done.gap.column)
          ? { gap: done.gap, choice: done.choice as string | null }
          : { gap: now!, choice: null };
      })
      .sort(
        (a, b) =>
          FIELD_ORDER.indexOf(a.gap.field) - FIELD_ORDER.indexOf(b.gap.field),
      );
  });
  const hasGap = (...fields: ColumnField[]) =>
    gapRows.some((r) => fields.includes(r.gap.field));

  const choicesNow = (): Choices => ({
    columns: $state.snapshot(ui.columns),
    description: $state.snapshot(ui.description),
  });
  function assign(next: Choices) {
    ui.columns = next.columns;
    ui.description = next.description;
  }

  function answerColumn(
    row: { gap: ColumnGap; choice: string | null },
    value: string,
  ) {
    const choice = value === NOT_IN_FILE ? "" : value;
    assign(
      answerGap(choicesNow(), row.gap, choice, row.choice ?? row.gap.column),
    );
    answered[row.gap.id] = { gap: row.gap, choice };
    if (choice !== "") adaptFormats(row.gap.field, choice);
  }

  // Fixed at load, so a question does not disappear as soon as it is answered.
  const missing = untrack(() => {
    const names = data.detected.map((c) =>
      (ui.headerRow === 0 ? String(c.index) : c.name).trim().toLowerCase(),
    );
    const found = (v: string) =>
      v !== "" && names.includes(v.trim().toLowerCase());
    const c = ui.columns;
    return {
      date: !found(c.bookingDate),
      amount:
        ui.amountMode === "split"
          ? !found(c.credit) && !found(c.debit)
          : !found(c.amount),
      indicator:
        ui.amountMode === "single_with_indicator" && !found(c.indicator),
      who:
        !data.saved &&
        !found(c.counterpartyName) &&
        !ui.description.some(found),
    };
  });
  const askDate = $derived(missing.date && !hasGap("bookingDate"));
  const askAmount = $derived(
    missing.amount && !hasGap("amount", "credit", "debit"),
  );
  const askIndicator = $derived(
    !askAmount && missing.indicator && !hasGap("indicator"),
  );
  const askWho = $derived(
    missing.who && !hasGap("counterpartyName", "description"),
  );
  const asks = $derived(askDate || askAmount || askIndicator || askWho);

  // A saved setup that fits this file needs no second look at its header line.
  const trusted = untrack(() => data.saved && gapsIn(data).length === 0);
  const lineCells = (context: typeof data, line: number) =>
    context.sampleRows[line - 1] ?? [];
  // A statement has at least a date, an amount and a text. Fewer names than that, or
  // values where names belong, mean the column names are on another line or nowhere.
  const askHeader = untrack(() => {
    const line = ui.headerRow ?? 1;
    if (line === 0 || data.sampleRows.length === 0) return false;
    const cells = lineCells(data, line).filter((cell) => cell.trim() !== "");
    return (
      (missing.date && missing.amount) ||
      ((missing.date || missing.amount) && cells.length < 3) ||
      (!trusted && looksLikeData(cells))
    );
  });
  let headerChosen = $state(false);
  const headerDoubt = $derived(
    !trusted &&
      !headerChosen &&
      (ui.headerRow ?? 0) > 0 &&
      looksLikeData(lineCells(result, ui.headerRow!)),
  );

  let formatNote = $state<string | null>(null);

  function forgetAnswers() {
    answered = {};
    named = null;
    headerChosen = true;
    formatNote = null;
  }

  // The names chosen before "no column names", to bring back with a header line.
  let named: Choices | null = null;
  function setHeaderRow(line: number | null) {
    if (line === 0 && ui.headerRow !== 0) {
      named = choicesNow();
      assign(toPositions(named, result.detected));
    } else if (line !== null && line > 0 && named) {
      assign(named);
      named = null;
    }
    ui.headerRow = line;
    headerChosen = true;
    answered = {};
    formatNote = null;
  }

  const headerChoices = $derived(
    result.sampleRows
      .slice(0, 10)
      .map((cells, i) => ({
        line: i + 1,
        text: cells.filter((c) => c.trim() !== "").join("  |  "),
      }))
      .filter((r) => r.text !== ""),
  );

  // Only ever called for a column the user has just picked, and says what it changed.
  function adaptFormats(field: ColumnField, column: string) {
    const samples =
      result.detected.find((c) => colKey(c) === column)?.samples ?? [];
    if (samples.length === 0) return;
    if (field === "bookingDate") {
      const next = dateFormatFor(samples[0]!, ui.dateFormat);
      if (next === ui.dateFormat) return;
      ui.dateFormat = next;
      formatNote = `Date format changed to ${next} to match that column.`;
    } else if (field === "amount" || field === "credit" || field === "debit") {
      const next = numberMarksFor(samples, {
        decimal: ui.decimalSeparator,
        thousands: ui.thousandsSeparator,
      });
      if (
        next.decimal === ui.decimalSeparator &&
        next.thousands === ui.thousandsSeparator
      ) {
        return;
      }
      ui.decimalSeparator = next.decimal;
      ui.thousandsSeparator = next.thousands;
      const mark = next.decimal === "," ? "comma" : "period";
      formatNote = `Number format changed to match that column (decimal ${mark}).`;
    }
  }

  // Nothing could be read at all, so there are no columns to ask about.
  const unreadable = $derived(result.sampleRows.length === 0);
  // A half-filled form is not an error yet: the questions above say what is left.
  const incomplete = $derived(
    ui.columns.bookingDate === "" ||
      (ui.amountMode === "split"
        ? ui.columns.credit === "" && ui.columns.debit === ""
        : ui.columns.amount === ""),
  );
  const shownErrors = $derived(
    gaps.length > 0
      ? []
      : result.errors.filter(
          (m) =>
            !(
              incomplete &&
              /^(columns\.|Choose (a column|the columns) )/.test(m)
            ),
        ),
  );
  const needsAnswers = $derived(
    asks || askHeader || headerDoubt || gapRows.length > 0,
  );
  const open = $derived(gaps.length > 0 || headerDoubt);
  const valid = $derived(
    result.profile !== null &&
      !previewError &&
      !headerInvalid &&
      !footerInvalid &&
      !open,
  );

  const columnName = (v: string) =>
    v === "" ? "not set" : byIndex ? `column ${Number(v) + 1}` : `“${v}”`;

  const summary = $derived(
    [
      `date from ${columnName(ui.columns.bookingDate)}`,
      ui.amountMode === "split"
        ? `money in from ${columnName(ui.columns.credit)}, money out from ${columnName(ui.columns.debit)}`
        : `amount from ${columnName(ui.columns.amount)}`,
      ui.columns.counterpartyName
        ? `name from ${columnName(ui.columns.counterpartyName)}`
        : null,
      ui.description.length > 0
        ? `text from ${ui.description.map(columnName).join(" and ")}`
        : null,
    ]
      .filter(Boolean)
      .join(", "),
  );

  let advancedOpen = $state(
    untrack(
      () =>
        data.preview.some((r) => r.error) ||
        (data.errors.length > 0 && !needsAnswers) ||
        !!saveErrors.name?.length,
    ),
  );
  let advanced = $state<HTMLDetailsElement | null>(null);

  function openAdvanced() {
    advancedOpen = true;
    advanced?.scrollIntoView({ block: "start" });
  }

  function toggleDescription(name: string, on: boolean) {
    ui.description = on
      ? [...ui.description, name]
      : ui.description.filter((d) => d !== name);
  }
</script>

<svelte:head>
  <title>Set up columns · Kept</title>
</svelte:head>

{#snippet description()}
  <span class="block break-all">
    {data.fileName} · {data.account.name}
    {#if !unreadable}
      · {plural(result.dataRowCount, "row")}
    {/if}
  </span>
  {#if !unreadable}
    <span class="block">Kept remembers this for the next file.</span>
  {/if}
{/snippet}

{#snippet amountFields(prefix: string)}
  <FormField label="Amounts are in" for="{prefix}-mode">
    <NativeSelect id="{prefix}-mode" bind:value={ui.amountMode} class="w-full">
      {#each MODES as [value, label] (value)}
        <option {value}>{label}</option>
      {/each}
    </NativeSelect>
  </FormField>
  {#if modeCols.includes("amount")}
    <ColumnSelect
      id="{prefix}-amount"
      label="Amount"
      bind:value={ui.columns.amount}
      {detected}
      {byIndex}
      required
      onpick={(v) => adaptFormats("amount", v)}
    />
  {/if}
  {#if modeCols.includes("indicator")}
    <ColumnSelect
      id="{prefix}-indicator"
      label="In or out"
      bind:value={ui.columns.indicator}
      {detected}
      {byIndex}
      required
    />
    <FormField
      label="Words that mean money in"
      for="{prefix}-credit-values"
      hint="Separate with commas."
    >
      <Input id="{prefix}-credit-values" bind:value={ui.creditValues} />
    </FormField>
    <FormField
      label="Words that mean money out"
      for="{prefix}-debit-values"
      hint="Separate with commas."
    >
      <Input id="{prefix}-debit-values" bind:value={ui.debitValues} />
    </FormField>
  {/if}
  {#if modeCols.includes("credit")}
    <ColumnSelect
      id="{prefix}-credit"
      label="Money in"
      bind:value={ui.columns.credit}
      {detected}
      {byIndex}
      onpick={(v) => adaptFormats("credit", v)}
    />
    <ColumnSelect
      id="{prefix}-debit"
      label="Money out"
      bind:value={ui.columns.debit}
      {detected}
      {byIndex}
      onpick={(v) => adaptFormats("debit", v)}
    />
  {/if}
{/snippet}

{#snippet dateField(prefix: string)}
  <ColumnSelect
    id="{prefix}-booking"
    label="Date"
    bind:value={ui.columns.bookingDate}
    {detected}
    {byIndex}
    required
    onpick={(v) => adaptFormats("bookingDate", v)}
  />
{/snippet}

{#snippet nameField(prefix: string)}
  <ColumnSelect
    id="{prefix}-name"
    label="Who you paid or were paid by"
    bind:value={ui.columns.counterpartyName}
    {detected}
    {byIndex}
  />
{/snippet}

{#snippet headerButton(line: number, label: string)}
  <button
    type="button"
    class={cn(
      "flex min-h-10 cursor-pointer items-center gap-3 rounded-md border px-3 text-start text-xs",
      line === ui.headerRow && !headerDoubt
        ? "border-primary bg-primary/5 font-medium"
        : "hover:bg-muted/50",
    )}
    aria-pressed={line === ui.headerRow && !headerDoubt}
    onclick={() => setHeaderRow(line)}
  >
    {#if line > 0}
      <span class="text-muted-foreground tabular-nums">{line}</span>
    {/if}
    <span class="truncate">{label}</span>
  </button>
{/snippet}

{#snippet copySetup()}
  <div class="flex items-end gap-2">
    <FormField
      label="Copy the setup of another account"
      for="m-copy"
      class="min-w-0 flex-1"
    >
      <NativeSelect id="m-copy" bind:value={copyFrom} class="w-full">
        <option value="">Choose a setup</option>
        {#each data.otherProfiles as p (p.accountId)}
          <option value={p.accountId}>{p.name} ({p.accountName})</option>
        {/each}
      </NativeSelect>
    </FormField>
    <Button variant="secondary" disabled={!copyable} onclick={applyCopy}>
      Copy
    </Button>
  </div>
{/snippet}

<div
  class="grid max-w-3xl grid-cols-[minmax(0,1fr)] gap-5 [&_[data-slot=native-select-wrapper]]:w-full [&_[data-slot=native-select]]:h-10"
>
  <PageHeader title="Check how your file is read" {description} />

  {#if previewError}
    <Alert.Root variant="destructive" class="border-destructive/40">
      <CircleAlertIcon />
      <Alert.Description>{previewError}</Alert.Description>
    </Alert.Root>
  {/if}
  {#if unreadable}
    <Alert.Root variant="destructive" class="border-destructive/40">
      <CircleAlertIcon />
      <Alert.Title>This file cannot be read</Alert.Title>
      <Alert.Description>
        {#each result.errors as message (message)}
          <p class="break-words">{message}</p>
        {:else}
          <p>The file is empty.</p>
        {/each}
      </Alert.Description>
    </Alert.Root>
  {:else}
    {#if data.saved && data.errors.length > 0 && gapRows.length === 0}
      <p class="text-sm">
        This file looks different from the last one. Check the columns again.
      </p>
    {/if}
    {#if shownErrors.length > 0}
      <Alert.Root variant="destructive" class="border-destructive/40">
        <CircleAlertIcon />
        <Alert.Description>
          <ul>
            {#each shownErrors as message (message)}
              <li class="break-words">{message}</li>
            {/each}
          </ul>
        </Alert.Description>
      </Alert.Root>
    {/if}
  {/if}

  {#if !unreadable && needsAnswers}
    <section
      class="grid grid-cols-[minmax(0,1fr)] gap-4 rounded-lg border p-4"
      aria-labelledby="ask-heading"
    >
      <h2 id="ask-heading" class="font-medium">
        {#if gapRows.length > 0 && (data.saved || copied)}
          This file does not match your setup
        {:else if !headerDoubt && (asks || gapRows.length > 0)}
          Kept could not find everything. Which column is it?
        {:else}
          Check the column names
        {/if}
      </h2>
      {#if askHeader || headerDoubt}
        <fieldset class="grid grid-cols-[minmax(0,1fr)] gap-1">
          <legend class="mb-2 text-sm">
            {#if headerDoubt}
              Line {ui.headerRow} looks like a payment, not column names. Choose the
              line with the names, or say there are none.
            {:else}
              Which line has the column names?
            {/if}
          </legend>
          {#each headerChoices as choice (choice.line)}
            {@render headerButton(choice.line, choice.text)}
          {/each}
          {@render headerButton(0, "The file has no column names")}
        </fieldset>
      {/if}
      {#each gapRows as row, i (row.gap.id)}
        {@const consequence = gapConsequence(
          row.gap.field,
          ui.defaultCurrency || data.account.currency,
        )}
        <div class="grid gap-1.5">
          <Label for="gap-{i}" class="block leading-snug break-words">
            {gapMessage(row.gap, { used: data.saved || copied, byIndex })}
          </Label>
          <NativeSelect
            id="gap-{i}"
            value={row.choice === null
              ? UNANSWERED
              : row.choice === ""
                ? NOT_IN_FILE
                : row.choice}
            aria-invalid={row.choice === null}
            onchange={(e) => answerColumn(row, e.currentTarget.value)}
          >
            <option value={UNANSWERED} disabled>
              Choose what to use instead
            </option>
            {#if row.gap.optional}
              <option value={NOT_IN_FILE}>Not in this file</option>
            {/if}
            {#each detected as column (column.index)}
              <option value={colKey(column)}>
                {byIndex ? `Column ${column.index + 1}` : column.name}
              </option>
            {/each}
          </NativeSelect>
          {#if consequence}
            <p class="text-muted-foreground text-xs">{consequence}</p>
          {/if}
        </div>
      {/each}
      {#if asks && !headerDoubt}
        <div class="grid items-start gap-4 sm:grid-cols-2">
          {#if askDate}{@render dateField("ask")}{/if}
          {#if askAmount}
            {@render amountFields("ask")}
          {:else if askIndicator}
            <ColumnSelect
              id="ask-indicator"
              label="In or out"
              bind:value={ui.columns.indicator}
              {detected}
              {byIndex}
              required
            />
          {/if}
          {#if askWho}{@render nameField("ask")}{/if}
        </div>
      {/if}
      {#if !data.saved && data.otherProfiles.length > 0}{@render copySetup()}{/if}
    </section>
  {/if}

  {#if !unreadable}
    <section
      class="grid grid-cols-[minmax(0,1fr)] gap-4 rounded-lg border p-4"
      aria-labelledby="example-heading"
      aria-live="polite"
      aria-busy={loading}
    >
      <h2 id="example-heading" class="flex items-center gap-2 font-medium">
        This is how Kept reads your file
        {#if loading}
          <Spinner class="size-4" aria-label="Reading the file again" />
        {/if}
      </h2>
      {#if formatNote}
        <p class="text-sm" role="status">{formatNote}</p>
      {/if}
      {#if example && !headerDoubt}
        <div class="bg-muted/50 grid gap-0.5 rounded-md p-3">
          <span class="text-muted-foreground text-sm break-words">
            {prefs.date(example.bookingDate)} · {paymentTitle(example)}
          </span>
          <span class="text-2xl font-semibold">
            <Amount
              value={shown(example.amount)}
              currency={example.currency}
              flow
            />
          </span>
        </div>
        {#if direction}
          <fieldset class="grid gap-2">
            <legend class="mb-2 text-sm font-medium">
              Did you pay this or receive it?
            </legend>
            <RadioGroup.Root
              bind:value={() => direction, setDirection}
              class="grid gap-2 sm:grid-cols-2"
            >
              {#each [{ value: "out", label: "I paid it (money out)" }, { value: "in", label: "I received it (money in)" }] as option (option.value)}
                <Label
                  for="m-sign-{option.value}"
                  class="has-[[data-state=checked]]:border-primary flex min-h-11 cursor-pointer items-center gap-3 rounded-md border px-3 py-2 font-normal"
                >
                  <RadioGroup.Item
                    value={option.value}
                    id="m-sign-{option.value}"
                  />
                  {option.label}
                </Label>
              {/each}
            </RadioGroup.Root>
            <p class="text-muted-foreground text-xs">
              Card statements often list purchases without a minus, so check a
              payment you remember.
            </p>
          </fieldset>
        {/if}
        {#if others.length > 0}
          <ul class="divide-y border-t text-sm">
            {#each others as tx, i (i)}
              <li class="flex items-baseline justify-between gap-3 py-2">
                <span class="min-w-0 truncate">
                  <span class="text-muted-foreground">
                    {prefs.date(tx.bookingDate)} ·
                  </span>
                  {paymentTitle(tx)}
                </span>
                <Amount value={shown(tx.amount)} currency={tx.currency} flow />
              </li>
            {/each}
          </ul>
        {/if}
      {:else}
        <p class="text-muted-foreground text-sm">
          {result.profile && !headerDoubt
            ? "No rows could be read from this file."
            : needsAnswers
              ? "Answer the questions above to see the first payment."
              : "Choose the columns under Advanced to see the first payment."}
        </p>
      {/if}
      {#if badRows.length > 0}
        <p class="text-destructive text-sm break-words">
          {badRows.length} of the first {result.preview.length} rows could not be
          read. Row {badRows[0]!.rowNumber}: {badRows[0]!.error}
          <button
            type="button"
            class="text-foreground cursor-pointer font-medium underline underline-offset-4"
            onclick={openAdvanced}
          >
            Fix in Advanced
          </button>
        </p>
      {/if}
    </section>

    {#if !needsAnswers}
      <p class="text-muted-foreground text-sm break-words">
        Using {summary}.
        <button
          type="button"
          class="text-foreground cursor-pointer font-medium underline underline-offset-4"
          onclick={openAdvanced}
        >
          Change
        </button>
      </p>
    {/if}
  {/if}

  <details
    bind:this={advanced}
    bind:open={advancedOpen}
    class="group min-w-0 scroll-mt-16 rounded-lg border"
  >
    <summary
      class="focus-visible:ring-ring/50 flex min-h-11 cursor-pointer list-none items-center justify-between gap-3 rounded-lg px-4 py-2 text-sm font-medium outline-none focus-visible:ring-[3px] [&::-webkit-details-marker]:hidden"
    >
      Advanced
      <ChevronDownIcon
        class="size-4 shrink-0 group-open:rotate-180"
        aria-hidden="true"
      />
    </summary>
    <div class="grid grid-cols-[minmax(0,1fr)] gap-6 border-t p-4">
      <section class="grid gap-3" aria-labelledby="columns-heading">
        <h2 id="columns-heading" class="text-sm font-medium">Columns</h2>
        <div class="grid items-start gap-4 sm:grid-cols-2">
          {#if !askDate}{@render dateField("m")}{/if}
          {#if !askAmount}{@render amountFields("m")}{/if}
          {#if !askWho}{@render nameField("m")}{/if}
          <ColumnSelect
            id="m-value"
            label="Value date"
            bind:value={ui.columns.valueDate}
            {detected}
            {byIndex}
          />
          <ColumnSelect
            id="m-currency"
            label="Currency"
            bind:value={ui.columns.currency}
            {detected}
            {byIndex}
          />
          <ColumnSelect
            id="m-iban"
            label="Their IBAN"
            bind:value={ui.columns.counterpartyIban}
            {detected}
            {byIndex}
          />
          <ColumnSelect
            id="m-reference"
            label="Payment reference"
            bind:value={ui.columns.reference}
            {detected}
            {byIndex}
          />
          <ColumnSelect
            id="m-external"
            label="Bank's own ID"
            bind:value={ui.columns.externalId}
            {detected}
            {byIndex}
          />
          <ColumnSelect
            id="m-balance"
            label="Balance after each payment"
            bind:value={ui.columns.balance}
            {detected}
            {byIndex}
          />
        </div>
        <fieldset class="grid content-start gap-1.5">
          <legend class="mb-1 text-sm leading-none font-medium">
            Description
          </legend>
          <p class="text-muted-foreground text-xs">
            Tick several columns to join them into one text.
          </p>
          <div
            class="mt-1 grid max-h-44 gap-1 overflow-y-auto rounded-md border p-2 sm:grid-cols-2"
          >
            {#each detected as column (column.index)}
              {@const id = `m-desc-${column.index}`}
              <div class="flex min-h-8 items-center gap-2 px-1">
                <Checkbox
                  {id}
                  checked={ui.description.includes(colKey(column))}
                  onCheckedChange={(v) =>
                    toggleDescription(colKey(column), v === true)}
                />
                <Label for={id} class="min-w-0 break-words">
                  {column.name || `Column ${column.index + 1}`}
                </Label>
              </div>
            {:else}
              <span class="text-muted-foreground text-sm">
                No columns found.
              </span>
            {/each}
          </div>
        </fieldset>
      </section>

      <section class="grid gap-3" aria-labelledby="formats-heading">
        <h2 id="formats-heading" class="text-sm font-medium">
          Dates and numbers
        </h2>
        <div class="grid items-start gap-4 sm:grid-cols-2">
          <FormField label="Date format" for="m-date">
            <NativeSelect id="m-date" bind:value={ui.dateFormat} class="w-full">
              {#each DATE_FORMATS as value (value)}
                <option {value}>{value}</option>
              {/each}
            </NativeSelect>
          </FormField>
          <FormField label="Decimal mark" for="m-decimal">
            <NativeSelect
              id="m-decimal"
              bind:value={ui.decimalSeparator}
              class="w-full"
            >
              <option value=".">Period ( . )</option>
              <option value=",">Comma ( , )</option>
            </NativeSelect>
          </FormField>
          <FormField label="Thousands mark" for="m-thousands">
            <NativeSelect
              id="m-thousands"
              bind:value={ui.thousandsSeparator}
              class="w-full"
            >
              {#each THOUSANDS as [value, label] (value)}
                <option {value}>{label}</option>
              {/each}
            </NativeSelect>
          </FormField>
          <FormField
            label="Currency if the file has none"
            for="m-currency-default"
          >
            <Input
              id="m-currency-default"
              bind:value={ui.defaultCurrency}
              maxlength={3}
              autocomplete="off"
              class="uppercase"
              placeholder={data.account.currency}
            />
          </FormField>
        </div>
      </section>

      <section class="grid gap-3" aria-labelledby="layout-heading">
        <h2 id="layout-heading" class="text-sm font-medium">File layout</h2>
        <div class="grid items-start gap-4 sm:grid-cols-2">
          {#if !isXlsx}
            <FormField label="Column separator" for="m-delimiter">
              <NativeSelect
                id="m-delimiter"
                bind:value={ui.delimiter}
                class="w-full"
              >
                {#each DELIMITERS as value (value)}
                  <option {value}>{DELIMITER_LABELS[value]}</option>
                {/each}
              </NativeSelect>
            </FormField>
            <FormField label="Text encoding" for="m-encoding">
              <NativeSelect
                id="m-encoding"
                bind:value={ui.encoding}
                class="w-full"
              >
                {#each ENCODINGS as value (value)}
                  <option {value}>{ENCODING_LABELS[value]}</option>
                {/each}
              </NativeSelect>
            </FormField>
          {/if}
          <FormField
            label="Line with the column names"
            for="m-header"
            errors={headerInvalid
              ? ["Enter a whole number, 0 or more."]
              : undefined}
            hint="0 if the file has no names."
          >
            <Input
              id="m-header"
              type="number"
              min="0"
              step="1"
              inputmode="numeric"
              bind:value={() => ui.headerRow, setHeaderRow}
            />
          </FormField>
          <FormField
            label="Lines to skip at the end"
            for="m-footer"
            errors={footerInvalid
              ? ["Enter a whole number, 0 or more."]
              : undefined}
            hint="Such as totals."
          >
            <Input
              id="m-footer"
              type="number"
              min="0"
              step="1"
              inputmode="numeric"
              bind:value={ui.skipFooterRows}
            />
          </FormField>
        </div>
      </section>

      <FormField
        label="Name of this setup"
        for="m-name-profile"
        errors={saveErrors.name}
      >
        <Input
          id="m-name-profile"
          bind:value={profileName}
          maxlength={80}
          disabled={saving}
          placeholder={defaultName}
        />
      </FormField>

      {#if (unreadable || data.saved || !needsAnswers) && data.otherProfiles.length > 0}
        {@render copySetup()}
      {/if}

      {#if result.preview.length > 0}
        <section class="grid min-w-0 gap-2" aria-labelledby="rows-heading">
          <h2 id="rows-heading" class="text-sm font-medium">
            First {result.preview.length} rows as read
          </h2>
          <div
            class="max-h-80 overflow-auto rounded-lg border [&_[data-slot=table-container]]:overflow-visible"
          >
            <Table.Root class="w-max min-w-full text-xs">
              <Table.Header class="bg-muted/50">
                <Table.Row>
                  <Table.Head class="w-12 text-end">#</Table.Head>
                  <Table.Head>Date</Table.Head>
                  <Table.Head class="text-end">Amount</Table.Head>
                  <Table.Head>Name</Table.Head>
                  <Table.Head>Description</Table.Head>
                </Table.Row>
              </Table.Header>
              <Table.Body>
                {#each result.preview as row (row.rowNumber)}
                  {@const tx = row.transaction}
                  <Table.Row
                    class={row.error ? "bg-destructive/10" : undefined}
                  >
                    <Table.Cell
                      class="text-muted-foreground text-end tabular-nums"
                    >
                      {row.rowNumber}
                    </Table.Cell>
                    {#if tx}
                      <Table.Cell class="whitespace-nowrap">
                        {prefs.date(tx.bookingDate)}
                      </Table.Cell>
                      <Table.Cell class="text-end">
                        <Amount
                          value={shown(tx.amount)}
                          currency={tx.currency}
                          flow
                        />
                      </Table.Cell>
                      <Table.Cell
                        class="max-w-48 truncate"
                        title={tx.counterpartyName ?? ""}
                      >
                        {tx.counterpartyName ?? "—"}
                      </Table.Cell>
                      <Table.Cell
                        class="max-w-64 truncate"
                        title={tx.description ?? ""}
                      >
                        {tx.description ?? "—"}
                      </Table.Cell>
                    {:else}
                      <Table.Cell
                        colspan={4}
                        class="text-destructive whitespace-normal"
                      >
                        {row.error ?? "Row could not be read."}
                      </Table.Cell>
                    {/if}
                  </Table.Row>
                {/each}
              </Table.Body>
            </Table.Root>
          </div>
        </section>
      {/if}

      {#if result.sampleRows.length > 0}
        <section class="grid min-w-0 gap-2" aria-labelledby="raw-heading">
          <h2 id="raw-heading" class="text-sm font-medium">
            The file itself: first {result.sampleRows.length} of {plural(
              result.rowCount,
              "line",
            )}
          </h2>
          <div
            class="max-h-80 overflow-auto rounded-lg border [&_[data-slot=table-container]]:overflow-visible"
          >
            <Table.Root class="w-max min-w-full text-xs">
              <Table.Body>
                {#each result.sampleRows as cells, i (i)}
                  <Table.Row
                    class={i + 1 === ui.headerRow
                      ? "bg-primary/10 font-semibold"
                      : undefined}
                  >
                    <Table.Cell
                      class="text-muted-foreground text-end tabular-nums"
                    >
                      {i + 1}
                    </Table.Cell>
                    {#each cells as cell, j (j)}
                      <Table.Cell class="max-w-48 truncate" title={cell}>
                        {cell}
                      </Table.Cell>
                    {/each}
                  </Table.Row>
                {/each}
              </Table.Body>
            </Table.Root>
          </div>
        </section>
      {/if}
    </div>
  </details>

  <form
    method="POST"
    action="?/save"
    class="bg-background/95 sticky bottom-0 z-10 -mx-4 grid gap-2 border-t px-4 py-3 backdrop-blur md:-mx-8 md:px-8"
    use:enhance={submitHandler({
      setPending: (v) => (saving = v),
      setErrors: (e) => {
        saveErrors = e;
        if (e.name?.length) advancedOpen = true;
      },
      knownFields: ["name", "profile"],
    })}
  >
    <input type="hidden" name="profile" value={profileJson} />
    <input
      type="hidden"
      name="name"
      value={profileName.trim() || defaultName}
    />
    {#each [...(saveErrors.form ?? []), ...(saveErrors.profile ?? []), ...(saveErrors.name ?? [])] as message (message)}
      <p class="text-destructive text-sm" role="alert">{message}</p>
    {/each}
    {#if !unreadable && (open || incomplete)}
      <p class="text-muted-foreground text-xs">
        {open
          ? "Answer the questions above to continue."
          : "Choose the date and amount columns to continue."}
      </p>
    {/if}
    <div class="flex items-center justify-between gap-3">
      {#if unreadable}
        <Button class="ms-auto h-10" href={resolve("/(app)/import")}>
          Choose another file
        </Button>
      {:else}
        <Button
          variant="outline"
          class="h-10"
          href={resolve("/(app)/import")}
          disabled={saving}
        >
          Back
        </Button>
        <Button
          type="submit"
          class="h-10"
          disabled={saving || loading || !valid}
        >
          {#if saving}<Spinner />Saving…{:else}Looks right, continue{/if}
        </Button>
      {/if}
    </div>
  </form>
</div>
