<script lang="ts">
  import { resolve } from "$app/paths";
  import { toast } from "svelte-sonner";
  import ChevronLeftIcon from "@lucide/svelte/icons/chevron-left";
  import HistoryIcon from "@lucide/svelte/icons/history";
  import TriangleAlertIcon from "@lucide/svelte/icons/triangle-alert";
  import * as Alert from "$lib/components/ui/alert";
  import { Button } from "$lib/components/ui/button";
  import * as Empty from "$lib/components/ui/empty";
  import Amount from "$lib/components/Amount.svelte";
  import ConfirmActionDialog from "$lib/components/ConfirmActionDialog.svelte";
  import PageHeader from "$lib/components/app/page-header.svelte";
  import LocalTime from "$lib/components/import/LocalTime.svelte";
  import { FORMAT_LABELS, formatPeriod, plural } from "$lib/import-ui";
  import { usePreferences } from "$lib/preferences.svelte";
  import type { PageProps } from "./$types";

  const prefs = usePreferences();

  let { data, form }: PageProps = $props();

  const account = $derived(data.account);
  const importHref = $derived(
    `${resolve("/(app)/import")}?account=${encodeURIComponent(account.id)}`,
  );

  let undoOpen = $state(false);
  let target = $state<(typeof data.imports)[number] | null>(null);

  let handled: unknown = null;
  $effect(() => {
    if (form && "success" in form && form.success && form !== handled) {
      handled = form;
      toast.success(
        `Import undone. ${plural(form.removedTransactions, "payment")} removed.`,
      );
    }
  });

  const lostEdits = $derived.by(() => {
    if (!target) return [];
    const impact = data.impacts[target.id]!;
    const lines: [number, string, string][] = [
      [impact.categorized, "category you set", "categories you set"],
      [impact.notes, "note", "notes"],
      [impact.taxYears, "tax year assignment", "tax year assignments"],
      [
        impact.deductionYears,
        "deduction year assignment",
        "deduction year assignments",
      ],
      [impact.billAllocations, "link to a bill", "links to bills"],
      [impact.pillar3a, "pillar 3a entry", "pillar 3a entries"],
      [impact.transferLinks, "transfer link", "transfer links"],
      [
        impact.mirrors,
        "payment filled in from a transfer",
        "payments filled in from transfers",
      ],
    ];
    return lines
      .filter(([n]) => n > 0)
      .map(([n, one, many]) => plural(n, one, many));
  });

  function askUndo(imp: (typeof data.imports)[number]) {
    target = imp;
    undoOpen = true;
  }
</script>

<svelte:head>
  <title>Import history · {account.name} · Kept</title>
</svelte:head>

{#snippet actions()}
  <Button href={importHref} class="h-10">Import statement</Button>
{/snippet}

<div class="grid max-w-3xl grid-cols-[minmax(0,1fr)] gap-5">
  <div class="grid gap-2">
    <a
      href={resolve("/(app)/accounts/[id]", { id: account.id })}
      class="text-muted-foreground hover:text-foreground inline-flex min-h-8 items-center gap-1 justify-self-start text-sm"
    >
      <ChevronLeftIcon class="size-4" aria-hidden="true" />
      {account.name}
    </a>
    <PageHeader
      title="Import history"
      actions={data.imports.length > 0 ? actions : undefined}
    />
  </div>

  {#if data.imports.length === 0}
    <Empty.Root class="border border-dashed">
      <Empty.Header>
        <Empty.Media variant="icon"><HistoryIcon /></Empty.Media>
        <Empty.Title>No imports yet</Empty.Title>
        <Empty.Description>
          Files you import into {account.name} are listed here, and you can undo them.
        </Empty.Description>
      </Empty.Header>
      <Empty.Content>
        <Button href={importHref}>Import statement</Button>
      </Empty.Content>
    </Empty.Root>
  {:else}
    <ul class="divide-y rounded-lg border">
      {#each data.imports as imp (imp.id)}
        <li class="flex items-start gap-3 px-3 py-3 text-sm">
          <div class="grid min-w-0 flex-1 gap-0.5">
            <span class="font-medium">
              {formatPeriod(imp.statementFrom, imp.statementTo, prefs.locale)}
            </span>
            <span class="tabular-nums">
              {plural(imp.newCount, "new payment")}{imp.duplicateCount > 0
                ? `, ${imp.duplicateCount} already there`
                : ""}
            </span>
            <span class="text-muted-foreground text-xs break-words">
              Imported <LocalTime ms={imp.createdAt} mode="datetime" /> ·
              <span class="break-all">{imp.fileName}</span>
              · {FORMAT_LABELS[imp.format]}
            </span>
            {#if imp.openingBalance !== null || imp.closingBalance !== null}
              <span
                class="text-muted-foreground flex flex-wrap items-center gap-x-1 text-xs"
              >
                Balance
                {#if imp.openingBalance !== null}
                  <Amount value={imp.openingBalance} currency={imp.currency} />
                {:else}?{/if}
                <span aria-label="to">→</span>
                {#if imp.closingBalance !== null}
                  <Amount value={imp.closingBalance} currency={imp.currency} />
                {:else}?{/if}
              </span>
            {/if}
            {#if imp.warnings.length > 0}
              <details class="text-xs">
                <summary
                  class="inline-flex min-h-8 cursor-pointer items-center gap-1 text-amber-700 dark:text-amber-400"
                >
                  <TriangleAlertIcon class="size-3.5" aria-hidden="true" />
                  {plural(imp.warnings.length, "warning")}
                </summary>
                <ul class="text-muted-foreground list-disc ps-4">
                  {#each imp.warnings as warning (warning)}
                    <li>{warning}</li>
                  {/each}
                </ul>
              </details>
            {/if}
          </div>
          <Button
            variant="ghost"
            class="h-10"
            aria-label="Undo the import of {imp.fileName}"
            onclick={() => askUndo(imp)}
          >
            Undo
          </Button>
        </li>
      {/each}
    </ul>
  {/if}
</div>

<ConfirmActionDialog
  bind:open={undoOpen}
  title="Undo this import?"
  description={`Removes the ${plural(target?.newCount ?? 0, "payment")} this import added. Payments that later files also contain are removed too, because this import added them first.`}
  action="?/undo"
  fields={{ importId: target?.id ?? "" }}
  confirmLabel="Undo import"
>
  {#if target}
    <p class="text-muted-foreground text-sm break-all">{target.fileName}</p>
    {#if lostEdits.length > 0}
      <Alert.Root variant="destructive">
        <TriangleAlertIcon />
        <Alert.Title>Your changes are lost too</Alert.Title>
        <Alert.Description>
          <ul class="list-disc ps-4">
            {#each lostEdits as line (line)}
              <li>{line}</li>
            {/each}
          </ul>
        </Alert.Description>
      </Alert.Root>
    {/if}
  {/if}
</ConfirmActionDialog>
