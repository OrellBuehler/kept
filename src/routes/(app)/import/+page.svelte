<script lang="ts">
  import FoldChevron from "$lib/components/app/fold-chevron.svelte";
  import { enhance } from "$app/forms";
  import { resolve } from "$app/paths";
  import { page } from "$app/state";
  import { tick, untrack } from "svelte";
  import FileIcon from "@lucide/svelte/icons/file-text";
  import LandmarkIcon from "@lucide/svelte/icons/landmark";
  import TriangleAlertIcon from "@lucide/svelte/icons/triangle-alert";
  import UploadIcon from "@lucide/svelte/icons/upload";
  import XIcon from "@lucide/svelte/icons/x";
  import { Button, buttonVariants } from "$lib/components/ui/button";
  import * as Empty from "$lib/components/ui/empty";
  import { NativeSelect } from "$lib/components/ui/native-select";
  import { Spinner } from "$lib/components/ui/spinner";
  import FormField from "$lib/components/FormField.svelte";
  import InstitutionLogo from "$lib/components/InstitutionLogo.svelte";
  import FormAlert from "$lib/components/app/form-alert.svelte";
  import PageHeader from "$lib/components/app/page-header.svelte";
  import LocalTime from "$lib/components/import/LocalTime.svelte";
  import { formError } from "$lib/form-errors";
  import { submitHandler } from "$lib/form-submit";
  import { MAX_UPLOAD_BYTES } from "$lib/import-constants";
  import { formatBytes, plural } from "$lib/import-ui";
  import { cn } from "$lib/utils";
  import type { PageProps } from "./$types";

  const RECENT = 5;

  let { data, form }: PageProps = $props();

  const multiple = $derived(data.accounts.length > 1);
  // Coming from an account that cannot take a file.
  const strayAccount = $derived(
    page.url.searchParams.has("account") && data.selectedAccountId === null,
  );
  // The server could not tell which account the file is for.
  let asking = $state(
    untrack(() => !!form?.errors && "accountId" in form.errors),
  );
  let changing = $state(
    untrack(
      () =>
        data.accounts.length > 1 &&
        !!form?.values?.accountId &&
        !data.selectedAccountId,
    ),
  );
  let accountId = $state(
    untrack(() => (form?.values?.accountId as string | undefined) ?? ""),
  );
  let accountSelect = $state<HTMLSelectElement | null>(null);
  let file = $state<File | null>(null);
  let dragging = $state(false);
  let pending = $state(false);
  let errors = $state<Record<string, string[]>>(
    untrack(() => form?.errors ?? {}),
  );
  let clientFileError = $state<string | null>(null);
  let fileInput = $state<HTMLInputElement | null>(null);
  let uploadForm = $state<HTMLFormElement | null>(null);
  let showAllRecent = $state(false);

  const fileErrors = $derived(
    clientFileError ? [clientFileError] : errors.file,
  );
  const showSelect = $derived(asking || changing);
  const pinned = $derived(
    showSelect
      ? null
      : (data.accounts.find((a) => a.id === data.selectedAccountId) ?? null),
  );
  const waiting = $derived(
    data.inbox.entries.filter((e) => e.status === "review"),
  );
  const handled = $derived(
    data.inbox.entries.filter((e) => e.status !== "review"),
  );
  const failed = $derived(handled.filter((e) => e.status === "failed").length);
  const recent = $derived(
    showAllRecent ? data.recentImports : data.recentImports.slice(0, RECENT),
  );

  async function setFile(next: File | null) {
    errors = {};
    asking = false;
    if (!changing) accountId = "";
    if (next && next.size > MAX_UPLOAD_BYTES) {
      clientFileError = `This file is ${formatBytes(next.size)}; the limit is 20 MB.`;
      file = null;
      if (fileInput) fileInput.value = "";
      return;
    }
    clientFileError = null;
    file = next;
    if (next) {
      await tick();
      uploadForm?.requestSubmit();
    }
  }

  function onDrop(event: DragEvent) {
    event.preventDefault();
    dragging = false;
    const dropped = event.dataTransfer?.files[0];
    if (!dropped || !fileInput || pending) return;
    const transfer = new DataTransfer();
    transfer.items.add(dropped);
    fileInput.files = transfer.files;
    void setFile(dropped);
  }

  function clearFile() {
    if (fileInput) fileInput.value = "";
    void setFile(null);
  }

  async function focusAccount() {
    await tick();
    accountSelect?.focus();
  }

  function changeAccount(event: MouseEvent) {
    event.preventDefault();
    accountId = data.selectedAccountId ?? "";
    changing = true;
    void focusAccount();
  }

  const enhanceUpload = submitHandler({
    setPending: (v) => (pending = v),
    setErrors: (e) => {
      errors = e;
      if (e.accountId) {
        asking = true;
        void focusAccount();
      }
    },
    knownFields: ["accountId", "file"],
  });
</script>

{#snippet accountOptions()}
  {#each data.accounts as account (account.id)}
    <option value={account.id}>
      {account.name} ({account.currency}){account.institutionName
        ? ` · ${account.institutionName}`
        : ""}
    </option>
  {/each}
{/snippet}

<svelte:head>
  <title>Import · Kept</title>
</svelte:head>

<div class="grid max-w-2xl grid-cols-[minmax(0,1fr)] gap-6">
  <PageHeader
    title="Import"
    description="Add payments from a file you download from your bank."
  />

  {#if waiting.length > 0}
    <section class="grid gap-2" aria-labelledby="waiting-heading">
      <h2 id="waiting-heading" class="text-sm font-medium">Waiting for you</h2>
      <ul class="divide-y rounded-lg border border-amber-500/50">
        {#each waiting as entry (entry.id)}
          <li class="flex items-center gap-3 px-3 py-3 text-sm">
            <TriangleAlertIcon
              class="size-4 shrink-0 text-amber-600 dark:text-amber-400"
              aria-hidden="true"
            />
            <div class="min-w-0 flex-1">
              <div class="truncate font-medium">{entry.fileName}</div>
              <div class="text-muted-foreground text-xs break-words">
                {[entry.accountName, entry.reason].filter(Boolean).join(" · ")}
              </div>
            </div>
            <form method="POST" action="?/reviewInbox">
              <input type="hidden" name="entryId" value={entry.id} />
              <Button type="submit" variant="outline" class="h-10">
                Review
              </Button>
            </form>
          </li>
        {/each}
      </ul>
    </section>
  {/if}

  {#if data.accounts.length === 0}
    <Empty.Root class="border border-dashed">
      <Empty.Header>
        <Empty.Media variant="icon"><LandmarkIcon /></Empty.Media>
        <Empty.Title>Add an account first</Empty.Title>
        <Empty.Description>
          A file is always imported into one of your accounts.
        </Empty.Description>
      </Empty.Header>
      <Empty.Content>
        <Button href={resolve("/(app)/accounts")}>Go to accounts</Button>
      </Empty.Content>
    </Empty.Root>
    <FormAlert message={formError(errors)} />
  {:else}
    <form
      bind:this={uploadForm}
      method="POST"
      action="?/upload"
      enctype="multipart/form-data"
      class="grid gap-4"
      use:enhance={(input) => {
        if (!file) {
          clientFileError ??= "Choose a file to import.";
          input.cancel();
          return;
        }
        return enhanceUpload(input);
      }}
    >
      <FormAlert message={formError(errors)} />

      <div class="grid gap-2">
        <div
          role="group"
          aria-label="File to import"
          class={cn(
            "flex min-h-52 flex-col items-center justify-center gap-3 rounded-xl border-2 border-dashed px-4 py-8 text-center",
            dragging ? "border-primary bg-primary/5" : "border-input",
            fileErrors?.length && "border-destructive/60",
          )}
          ondragover={(e) => {
            e.preventDefault();
            dragging = true;
          }}
          ondragleave={() => (dragging = false)}
          ondrop={onDrop}
        >
          <input
            bind:this={fileInput}
            id="import-file"
            name="file"
            type="file"
            accept=".xml,.sta,.mt940,.940,.csv,.txt,.xlsx"
            class="peer sr-only noscript:not-sr-only noscript:max-w-full noscript:text-sm"
            aria-label="Statement file"
            aria-describedby="import-file-hint"
            aria-invalid={!!fileErrors?.length}
            onchange={(e) => setFile(e.currentTarget.files?.[0] ?? null)}
          />
          {#if pinned && multiple}
            <input type="hidden" name="accountId" value={pinned.id} />
            <div
              class="flex max-w-full flex-wrap items-center justify-center gap-x-3 text-sm"
            >
              <span class="flex min-w-0 items-center gap-2">
                {#if pinned.institution}
                  <InstitutionLogo institution={pinned.institution} size="md" />
                {/if}
                <span class="min-w-0 break-words">
                  Into <span class="font-medium">{pinned.name}</span>
                </span>
              </span>
              <a
                class="py-2 font-medium underline underline-offset-4"
                href={resolve("/(app)/import")}
                onclick={changeAccount}
              >
                Change
              </a>
            </div>
          {:else if strayAccount && multiple && !showSelect}
            <p class="text-muted-foreground max-w-sm text-sm">
              The account you came from is archived or no longer there. Kept
              finds the account from the file.
            </p>
          {/if}

          {#if pending}
            <Spinner class="size-6" />
            <p class="text-sm break-all" role="status">
              Reading {file?.name}…
            </p>
          {:else if file}
            <div
              class="bg-muted flex w-full max-w-sm items-center gap-3 rounded-md px-3 py-2 text-start"
            >
              <FileIcon class="text-muted-foreground size-5 shrink-0" />
              <div class="min-w-0 flex-1">
                <div class="truncate text-sm font-medium">{file.name}</div>
                <div class="text-muted-foreground text-xs tabular-nums">
                  {formatBytes(file.size)}
                </div>
              </div>
              <Button
                type="button"
                variant="ghost"
                size="icon"
                onclick={clearFile}
                aria-label="Remove file"
              >
                <XIcon />
              </Button>
            </div>
          {:else}
            <UploadIcon class="text-muted-foreground size-8 noscript:hidden" />
            <p class="hidden text-sm sm:block noscript:hidden">
              Drop your statement file here
            </p>
          {/if}

          {#if showSelect}
            <FormField
              label="Account"
              for="import-account"
              errors={errors.accountId}
              class="w-full max-w-sm text-start"
            >
              <NativeSelect
                id="import-account"
                name="accountId"
                bind:ref={accountSelect}
                bind:value={accountId}
                class="w-full [&_[data-slot=native-select]]:h-10"
                required={asking}
                aria-invalid={!!errors.accountId?.length}
                onchange={() => delete errors.accountId}
              >
                <option value="" disabled={asking}>
                  {asking ? "Choose an account" : "Find it from the file"}
                </option>
                {@render accountOptions()}
              </NativeSelect>
            </FormField>
            {#if asking}
              <noscript>
                <p class="text-muted-foreground text-sm">
                  Choose the file again, then upload it.
                </p>
              </noscript>
            {/if}
          {:else if multiple && !pinned}
            <noscript>
              <FormField
                label="Account (optional)"
                for="import-account"
                class="w-full max-w-sm text-start"
              >
                <NativeSelect
                  id="import-account"
                  name="accountId"
                  class="w-full [&_[data-slot=native-select]]:h-10"
                >
                  <option value="">Find it from the file</option>
                  {@render accountOptions()}
                </NativeSelect>
              </FormField>
            </noscript>
          {/if}

          {#if !pending}
            {#if file && !fileErrors?.length}
              <Button
                type="submit"
                class="h-10"
                disabled={asking && accountId === ""}
              >
                Continue
              </Button>
            {:else}
              <label
                for="import-file"
                class={cn(
                  buttonVariants(),
                  "[input:focus-visible~&]:ring-ring/50 h-11 cursor-pointer px-6 noscript:hidden [input:focus-visible~&]:ring-[3px]",
                )}
              >
                {file ? "Choose another file" : "Choose file"}
              </label>
              <noscript>
                <button type="submit" class={buttonVariants()}>
                  Upload the chosen file
                </button>
              </noscript>
            {/if}
          {/if}
        </div>
        {#if fileErrors?.length}
          <p class="text-destructive text-sm" role="alert">{fileErrors[0]}</p>
        {/if}
        <p id="import-file-hint" class="text-muted-foreground text-xs">
          CAMT (.xml), MT940, CSV or Excel, up to 20 MB.
          {#if multiple}Kept finds the account from the file where it can.{/if}
          You check everything before it is saved.
        </p>
      </div>
    </form>
  {/if}

  {#if data.recentImports.length > 0}
    <section class="grid gap-2" aria-labelledby="recent-heading">
      <h2 id="recent-heading" class="text-sm font-medium">Recent imports</h2>
      <ul class="divide-y rounded-lg border">
        {#each recent as imp (imp.id)}
          <li>
            <a
              href={resolve("/(app)/accounts/[id]/imports", {
                id: imp.accountId,
              })}
              class="hover:bg-muted/50 focus-visible:ring-ring/50 flex items-start justify-between gap-3 px-3 py-2.5 text-sm outline-none focus-visible:ring-[3px] focus-visible:ring-inset"
            >
              <span class="grid min-w-0">
                <span class="truncate">{imp.fileName}</span>
                <span class="text-muted-foreground text-xs">
                  {imp.accountName} · {imp.newCount} new{imp.duplicateCount > 0
                    ? `, ${imp.duplicateCount} already there`
                    : ""}
                </span>
                {#if imp.warnings.length > 0}
                  <span
                    class="inline-flex items-center gap-1 text-xs text-amber-700 dark:text-amber-400"
                  >
                    <TriangleAlertIcon class="size-3" aria-hidden="true" />
                    {plural(imp.warnings.length, "warning")}
                  </span>
                {/if}
              </span>
              <LocalTime
                ms={imp.createdAt}
                class="text-muted-foreground shrink-0 text-xs"
              />
            </a>
          </li>
        {/each}
      </ul>
      {#if data.recentImports.length > RECENT && !showAllRecent}
        <Button
          variant="ghost"
          class="text-muted-foreground justify-self-start"
          onclick={() => (showAllRecent = true)}
        >
          Show {data.recentImports.length - RECENT} more
        </Button>
      {/if}
    </section>
  {:else if data.accounts.length > 0}
    <p class="text-muted-foreground text-sm">No imports yet.</p>
  {/if}

  {#if data.inbox.enabled}
    <details class="rounded-lg border">
      <summary
        class="focus-visible:ring-ring/50 flex min-h-11 cursor-pointer list-none items-center gap-2 rounded-lg px-3 py-2 text-sm font-medium outline-none focus-visible:ring-[3px] [&::-webkit-details-marker]:hidden"
      >
        <FoldChevron />
        <span class="flex-1">Watch folder</span>
        {#if failed > 0}
          <span class="text-destructive text-xs">{failed} failed</span>
        {/if}
      </summary>
      <div class="grid gap-2 border-t px-3 py-3 text-sm">
        <p class="text-muted-foreground">
          Files you put into your inbox folder are imported by themselves when
          they match an account and nothing needs checking.
          {#if data.inbox.lastScan}
            Last checked: <LocalTime
              ms={data.inbox.lastScan.at}
              class="text-foreground"
            />.
          {:else}
            Not checked yet.
          {/if}
        </p>
        {#if handled.length > 0}
          <ul class="divide-y">
            {#each handled as entry (entry.id)}
              <li class="flex items-start justify-between gap-3 py-2">
                <div class="min-w-0">
                  <div class="truncate">{entry.fileName}</div>
                  <div
                    class={cn(
                      "text-xs break-words",
                      entry.status === "failed"
                        ? "text-destructive"
                        : "text-muted-foreground",
                    )}
                  >
                    {#if entry.status === "imported"}
                      {[
                        entry.accountName,
                        `${entry.newCount ?? 0} new`,
                        entry.duplicateCount
                          ? `${entry.duplicateCount} already there`
                          : null,
                      ]
                        .filter(Boolean)
                        .join(" · ")}
                    {:else}
                      {[
                        entry.status === "failed"
                          ? "Failed"
                          : "Already imported",
                        entry.accountName,
                        entry.reason,
                      ]
                        .filter(Boolean)
                        .join(" · ")}
                    {/if}
                  </div>
                </div>
                <LocalTime
                  ms={entry.updatedAt}
                  class="text-muted-foreground shrink-0 text-xs"
                />
              </li>
            {/each}
          </ul>
        {/if}
      </div>
    </details>
  {/if}
</div>
