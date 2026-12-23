<script lang="ts">
  import FoldChevron from "$lib/components/app/fold-chevron.svelte";
  import PageHeader from "$lib/components/app/page-header.svelte";
  import { resolve } from "$app/paths";
  import { untrack } from "svelte";
  import ChevronDownIcon from "@lucide/svelte/icons/chevron-down";
  import DownloadIcon from "@lucide/svelte/icons/download";
  import FolderArchiveIcon from "@lucide/svelte/icons/folder-archive";
  import LandmarkIcon from "@lucide/svelte/icons/landmark";
  import ReceiptIcon from "@lucide/svelte/icons/receipt";
  import WalletIcon from "@lucide/svelte/icons/wallet";
  import { Button } from "$lib/components/ui/button";
  import * as Card from "$lib/components/ui/card";
  import * as Collapsible from "$lib/components/ui/collapsible";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu";
  import { Input } from "$lib/components/ui/input";
  import { Label } from "$lib/components/ui/label";
  import { NativeSelect } from "$lib/components/ui/native-select";
  import { Switch } from "$lib/components/ui/switch";
  import FormField from "$lib/components/FormField.svelte";
  import { usePreferences } from "$lib/preferences.svelte";
  import { sections } from "../settings/sections";
  import type { PageProps } from "./$types";

  const prefs = usePreferences();
  const integrations = sections.find((s) => s.label === "Integrations");

  let { data }: PageProps = $props();

  function pad(n: number) {
    return String(n).padStart(2, "0");
  }
  function lastFullMonth(today: string) {
    const [y, m] = today.split("-").map(Number) as [number, number];
    const year = m === 1 ? y - 1 : y;
    const month = m === 1 ? 12 : m - 1;
    const lastDay = new Date(Date.UTC(year, month, 0)).getUTCDate();
    return {
      from: `${year}-${pad(month)}-01`,
      to: `${year}-${pad(month)}-${pad(lastDay)}`,
    };
  }

  const initial = untrack(() => lastFullMonth(data.today));
  const thisYear = untrack(() => Number(data.today.slice(0, 4)));
  const years = Array.from({ length: 10 }, (_, i) => thisYear - i);
  let folderYear = $state(thisYear - 1);

  let statementOpen = $state(false);
  let showArchived = $state(false);
  let accountId = $state("");
  let from = $state(initial.from);
  let to = $state(initial.to);

  const hasArchived = $derived(data.accounts.some((a) => a.archived));
  const visible = $derived(
    data.accounts.filter((a) => showArchived || !a.archived),
  );
  const selectedVisible = $derived(visible.some((a) => a.id === accountId));
  const rangeInvalid = $derived(from !== "" && to !== "" && from > to);
  const canDownload = $derived(
    selectedVisible && from !== "" && to !== "" && !rangeInvalid,
  );

  $effect(() => {
    if (!selectedVisible) {
      accountId = visible[0]?.id ?? "";
    }
  });

  const netWorthHref = resolve("/(app)/reports/[kind]", { kind: "net-worth" });
</script>

<svelte:head>
  <title>Reports · Kept</title>
</svelte:head>

<PageHeader
  title="Reports"
  description="Files to keep or share."
  class="mb-6"
/>

{#snippet heading(title: string, question: string, Icon: typeof LandmarkIcon)}
  <div
    class="bg-muted text-muted-foreground flex size-9 shrink-0 items-center justify-center rounded-md"
    aria-hidden="true"
  >
    <Icon class="size-4" />
  </div>
  <div class="min-w-0 flex-1 basis-48">
    <h2 class="font-medium">{title}</h2>
    <p class="text-muted-foreground text-sm">{question}</p>
  </div>
{/snippet}

<Card.Root class="max-w-3xl gap-0 divide-y py-0">
  <Collapsible.Root bind:open={statementOpen} class="p-4">
    <div class="flex flex-wrap items-center gap-3">
      {@render heading(
        "Account statement",
        "What came in and went out of one account?",
        LandmarkIcon,
      )}
      {#if data.accounts.length === 0}
        <Button
          variant="outline"
          class="ms-auto"
          href={resolve("/(app)/accounts")}
        >
          Add an account first
        </Button>
      {:else}
        <Collapsible.Trigger>
          {#snippet child({ props })}
            <Button {...props} variant="outline" class="ms-auto">
              <FoldChevron />
              Choose account
            </Button>
          {/snippet}
        </Collapsible.Trigger>
      {/if}
    </div>
    {#if data.accounts.length > 0}
      <Collapsible.Content>
        <form
          method="GET"
          action={resolve("/(app)/reports/[kind]", { kind: "statement" })}
          data-sveltekit-reload
          class="grid grid-cols-1 gap-4 pt-4 sm:grid-cols-2"
          onsubmit={(e) => {
            if (!canDownload) e.preventDefault();
          }}
        >
          <FormField
            label="Account"
            for="report-account"
            class="sm:col-span-2 [&_[data-slot=native-select-wrapper]]:w-full"
          >
            <NativeSelect
              id="report-account"
              name="account"
              bind:value={accountId}
              class="h-10 w-full"
              required
            >
              {#each visible as account (account.id)}
                <option value={account.id}>
                  {account.name} ({account.currency}){account.iban &&
                  prefs.iban(account.iban)
                    ? ` · ${prefs.iban(account.iban)}`
                    : ""}{account.archived ? " · archived" : ""}
                </option>
              {/each}
            </NativeSelect>
          </FormField>
          {#if hasArchived}
            <div class="flex items-center gap-2 sm:col-span-2">
              <Switch id="report-archived" bind:checked={showArchived} />
              <Label for="report-archived">Show archived accounts</Label>
            </div>
          {/if}
          <FormField label="From" for="report-from">
            <Input
              id="report-from"
              name="from"
              type="date"
              class="h-10"
              bind:value={from}
              required
              max={to || undefined}
              aria-invalid={rangeInvalid}
            />
          </FormField>
          <FormField
            label="To"
            for="report-to"
            errors={rangeInvalid
              ? ["The end date must not be before the start date."]
              : []}
          >
            <Input
              id="report-to"
              name="to"
              type="date"
              class="h-10"
              bind:value={to}
              required
              min={from || undefined}
              aria-invalid={rangeInvalid}
            />
          </FormField>
          <div class="sm:col-span-2">
            <Button type="submit" class="h-10" disabled={!canDownload}>
              <DownloadIcon />
              Download PDF
            </Button>
          </div>
        </form>
      </Collapsible.Content>
    {/if}
  </Collapsible.Root>

  <div class="flex flex-wrap items-center gap-3 p-4">
    {@render heading(
      "Bills",
      "Which bills are paid or still to pay?",
      ReceiptIcon,
    )}
    <Button
      variant="outline"
      class="ms-auto"
      href={resolve("/(app)/reports/[kind]", { kind: "bills" })}
      data-sveltekit-reload
      download
    >
      <DownloadIcon />
      Download PDF
    </Button>
  </div>

  <div class="flex flex-wrap items-center gap-3 p-4">
    {@render heading(
      "Net worth",
      "What do I own now, and how has it changed?",
      WalletIcon,
    )}
    {#if data.hasShared}
      <DropdownMenu.Root>
        <DropdownMenu.Trigger>
          {#snippet child({ props })}
            <Button {...props} variant="outline" class="ms-auto">
              <DownloadIcon />
              Download PDF
              <ChevronDownIcon />
            </Button>
          {/snippet}
        </DropdownMenu.Trigger>
        <DropdownMenu.Content align="end" class="min-w-48">
          <DropdownMenu.Item class="min-h-10">
            {#snippet child({ props })}
              <a
                {...props}
                href="{netWorthHref}?basis=share"
                data-sveltekit-reload
                download
              >
                My share
              </a>
            {/snippet}
          </DropdownMenu.Item>
          <DropdownMenu.Item class="min-h-10">
            {#snippet child({ props })}
              <a {...props} href={netWorthHref} data-sveltekit-reload download>
                Total
              </a>
            {/snippet}
          </DropdownMenu.Item>
        </DropdownMenu.Content>
      </DropdownMenu.Root>
    {:else}
      <Button
        variant="outline"
        class="ms-auto"
        href={netWorthHref}
        data-sveltekit-reload
        download
      >
        <DownloadIcon />
        Download PDF
      </Button>
    {/if}
  </div>

  <div class="flex flex-wrap items-center gap-3 p-4">
    {@render heading(
      "Year-end folder",
      "Everything for one year's tax return?",
      FolderArchiveIcon,
    )}
    <form
      method="GET"
      action={resolve("/(app)/reports/year-end")}
      data-sveltekit-reload
      class="ms-auto flex items-center gap-2"
    >
      <NativeSelect name="year" aria-label="Year" bind:value={folderYear}>
        {#each years as year (year)}
          <option value={year}>{year}</option>
        {/each}
      </NativeSelect>
      <Button type="submit" variant="outline">
        <DownloadIcon />
        Download ZIP
      </Button>
    </form>
  </div>
</Card.Root>

<p class="text-muted-foreground mt-4 max-w-3xl text-sm">
  Tax reports are on the <a
    class="text-foreground underline underline-offset-2"
    href={resolve("/(app)/taxes")}
  >
    Taxes
  </a>
  page. To send a report to a document system, use Integrations in
  <a
    class="text-foreground underline underline-offset-2"
    href={resolve(integrations?.route ?? "/(app)/settings/account")}
  >
    Settings
  </a>.
</p>
