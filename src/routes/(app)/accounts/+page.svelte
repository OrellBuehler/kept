<script lang="ts">
  import PageHeader from "$lib/components/app/page-header.svelte";
  import { resolve } from "$app/paths";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu";
  import * as Empty from "$lib/components/ui/empty";
  import { Button } from "$lib/components/ui/button";
  import AccountFormDialog from "$lib/components/AccountFormDialog.svelte";
  import Amount from "$lib/components/Amount.svelte";
  import ConfirmActionDialog from "$lib/components/ConfirmActionDialog.svelte";
  import InstitutionLogo from "$lib/components/InstitutionLogo.svelte";
  import InstitutionFormDialog from "$lib/components/InstitutionFormDialog.svelte";
  import { ACCOUNT_TYPE_LABELS } from "$lib/account-types";
  import { isSpendingAccount } from "$lib/ledger-types";
  import { daysSince, formatAgo } from "$lib/format";
  import { FULL_SHARE_BPS, formatShare, minor, type Minor } from "$lib/money";
  import ExternalLinkIcon from "@lucide/svelte/icons/external-link";
  import LandmarkIcon from "@lucide/svelte/icons/landmark";
  import MoreHorizontalIcon from "@lucide/svelte/icons/ellipsis";
  import PencilIcon from "@lucide/svelte/icons/pencil";
  import PlusIcon from "@lucide/svelte/icons/plus";
  import Trash2Icon from "@lucide/svelte/icons/trash-2";
  import TriangleAlertIcon from "@lucide/svelte/icons/triangle-alert";
  import type { PageData, PageProps } from "./$types";

  type Account = PageData["accounts"][number];
  type Institution = PageData["institutions"][number];

  const STALE_DAYS = 45;

  let { data }: PageProps = $props();

  let showArchived = $state(false);
  let accountOpen = $state(false);
  let accountInstitutionId = $state("");
  let institutionOpen = $state(false);
  let editingInstitution = $state<Institution | null>(null);
  let deleteInstitutionOpen = $state(false);
  let deletingInstitution = $state<Institution | null>(null);

  const now = Date.now();

  const active = $derived(data.accounts.filter((a) => !a.archived));
  const archivedCount = $derived(data.accounts.length - active.length);
  const visible = $derived(showArchived ? data.accounts : active);

  const totals = $derived.by(() => {
    const currencies = [...new Set(active.map((a) => a.currency))].sort();
    return currencies.map((currency) => {
      const inCurrency = active.filter((a) => a.currency === currency);
      return {
        currency,
        sum: minor(inCurrency.reduce((sum, a) => sum + a.balance, 0)) as Minor,
        share: minor(
          inCurrency.reduce((sum, a) => sum + a.shareBalance, 0),
        ) as Minor,
        shared: inCurrency.some((a) => a.shareBps < FULL_SHARE_BPS),
      };
    });
  });

  const groups = $derived.by(() => {
    const result: {
      key: string;
      institution: Institution | null;
      accounts: Account[];
    }[] = data.institutions.map((institution) => ({
      key: institution.id,
      institution,
      accounts: visible.filter((a) => a.institution?.id === institution.id),
    }));
    result.push({
      key: "other",
      institution: null,
      accounts: visible.filter((a) => a.institution === null),
    });
    // An institution stays listed while it has nothing at all, so it can be edited or removed.
    return result.filter(
      (g) => g.accounts.length > 0 || g.institution?.accountCount === 0,
    );
  });

  function openAddAccount(institutionId = "") {
    accountInstitutionId = institutionId;
    accountOpen = true;
  }
  function openAddInstitution() {
    editingInstitution = null;
    institutionOpen = true;
  }
  function openEditInstitution(i: Institution) {
    editingInstitution = i;
    institutionOpen = true;
  }
  function askDeleteInstitution(i: Institution) {
    deletingInstitution = i;
    deleteInstitutionOpen = true;
  }
  function staleAgo(a: Account) {
    if (a.archived || a.lastImportAt === null || !isSpendingAccount(a.type)) {
      return null;
    }
    // "Nothing new to import", confirmed by the user, counts like an import.
    const checked = (a.lastCheckedAt ?? 0) > a.lastImportAt;
    const freshAt = checked ? a.lastCheckedAt! : a.lastImportAt;
    if (daysSince(freshAt, now) <= STALE_DAYS) return null;
    return `${checked ? "Last checked" : "Last import"} ${formatAgo(freshAt, now)}`;
  }
  function details(a: Account) {
    return [
      a.type === "other" ? null : ACCOUNT_TYPE_LABELS[a.type],
      a.shareBps < FULL_SHARE_BPS ? `Shared ${formatShare(a.shareBps)}` : null,
      a.noticeMonths !== null
        ? `${a.noticeMonths} ${a.noticeMonths === 1 ? "month's" : "months'"} notice`
        : null,
      a.lastBookingDate === null && a.balance === 0
        ? isSpendingAccount(a.type)
          ? "No payments yet"
          : "No balance yet"
        : null,
      a.archived ? "Archived" : null,
    ]
      .filter(Boolean)
      .join(" · ");
  }
</script>

<svelte:head>
  <title>Accounts · Kept</title>
</svelte:head>

<div class="grid grid-cols-[minmax(0,1fr)] gap-6">
  <PageHeader title="Accounts">
    {#snippet actions()}
      {#if data.accounts.length > 0}
        <Button class="h-10" onclick={() => openAddAccount()}>
          <PlusIcon /> Add account
        </Button>
      {/if}
    {/snippet}
  </PageHeader>

  {#if data.accounts.length === 0}
    <Empty.Root class="border border-dashed">
      <Empty.Header>
        <Empty.Media variant="icon"><LandmarkIcon /></Empty.Media>
        <Empty.Title>Add your first account</Empty.Title>
        <Empty.Description>
          Then import a statement from your bank to see your payments and
          balance.
        </Empty.Description>
      </Empty.Header>
      <Empty.Content>
        <Button class="h-10" onclick={() => openAddAccount()}>
          <PlusIcon /> Add account
        </Button>
      </Empty.Content>
    </Empty.Root>
  {:else if totals.length > 0}
    <section aria-label="Total" class="flex flex-wrap gap-x-10 gap-y-3">
      {#each totals as t (t.currency)}
        <div class="grid gap-0.5">
          <span class="text-muted-foreground text-sm">
            {totals.length > 1 ? `Total ${t.currency}` : "Total"}
          </span>
          <Amount
            value={t.sum}
            currency={t.currency}
            class="text-3xl font-semibold tracking-tight"
          />
          {#if t.shared}
            <span class="text-muted-foreground text-sm">
              My share
              <Amount
                value={t.share}
                currency={t.currency}
                class="text-foreground"
              />
            </span>
          {/if}
        </div>
      {/each}
    </section>
  {/if}

  {#if data.accounts.length > 0 && active.length === 0 && !showArchived}
    <p class="text-muted-foreground text-sm">All accounts are archived.</p>
  {/if}

  {#each groups as group (group.key)}
    {@const name = group.institution?.name ?? "Other"}
    <section class="grid grid-cols-[minmax(0,1fr)] gap-2" aria-label={name}>
      <div class="flex min-h-9 items-center justify-between gap-2">
        <h2 class="flex min-w-0 items-center gap-2 text-sm font-medium">
          {#if group.institution}
            <InstitutionLogo institution={group.institution} />
          {/if}
          <span class="truncate">{name}</span>
        </h2>
        {#if group.institution}
          {@const institution = group.institution}
          <DropdownMenu.Root>
            <DropdownMenu.Trigger>
              {#snippet child({ props })}
                <Button
                  {...props}
                  variant="ghost"
                  size="icon"
                  aria-label="Actions for {institution.name}"
                >
                  <MoreHorizontalIcon />
                </Button>
              {/snippet}
            </DropdownMenu.Trigger>
            <DropdownMenu.Content align="end" class="w-60">
              <DropdownMenu.Item
                onSelect={() => openAddAccount(institution.id)}
              >
                <PlusIcon /> Add account here
              </DropdownMenu.Item>
              {#if institution.websiteUrl}
                <DropdownMenu.Item>
                  {#snippet child({ props })}
                    <a
                      href={institution.websiteUrl}
                      target="_blank"
                      rel="external noopener noreferrer"
                      {...props}
                    >
                      <ExternalLinkIcon /> Open website
                    </a>
                  {/snippet}
                </DropdownMenu.Item>
              {/if}
              <DropdownMenu.Item
                onSelect={() => openEditInstitution(institution)}
              >
                <PencilIcon /> Edit bank or provider
              </DropdownMenu.Item>
              <DropdownMenu.Item
                variant="destructive"
                onSelect={() => askDeleteInstitution(institution)}
              >
                <Trash2Icon /> Delete bank or provider
              </DropdownMenu.Item>
            </DropdownMenu.Content>
          </DropdownMenu.Root>
        {/if}
      </div>

      {#if group.accounts.length === 0}
        <p
          class="text-muted-foreground rounded-lg border border-dashed p-3 text-sm"
        >
          No accounts yet.
        </p>
      {:else}
        <ul class="bg-card divide-y overflow-hidden rounded-lg border">
          {#each group.accounts as account (account.id)}
            {@const ago = staleAgo(account)}
            <li>
              <a
                href={resolve("/(app)/accounts/[id]", { id: account.id })}
                class="hover:bg-muted/50 focus-visible:ring-ring/50 flex min-h-16 items-center justify-between gap-3 px-4 py-3 outline-none focus-visible:ring-[3px] focus-visible:ring-inset"
              >
                <span class="grid min-w-0 gap-0.5">
                  <span
                    class={[
                      "font-medium break-words",
                      account.archived && "text-muted-foreground",
                    ]}
                  >
                    {account.name}
                  </span>
                  {#if details(account)}
                    <span class="text-muted-foreground text-xs">
                      {details(account)}
                    </span>
                  {/if}
                  {#if ago}
                    <span
                      class="flex items-center gap-1 text-xs text-amber-700 dark:text-amber-400"
                    >
                      <TriangleAlertIcon
                        class="size-3.5 shrink-0"
                        aria-hidden="true"
                      />
                      {ago}
                    </span>
                  {/if}
                </span>
                <span class="shrink-0 text-end">
                  <Amount
                    value={account.balance}
                    currency={account.currency}
                    class="text-lg font-semibold"
                  />
                  {#if account.shareBps < FULL_SHARE_BPS}
                    <span class="text-muted-foreground block text-xs">
                      My share
                      <Amount
                        value={account.shareBalance}
                        currency={account.currency}
                      />
                    </span>
                  {/if}
                </span>
              </a>
            </li>
          {/each}
        </ul>
      {/if}
    </section>
  {/each}

  <div class="flex flex-wrap gap-x-2 gap-y-1">
    {#if archivedCount > 0}
      <Button
        variant="ghost"
        class="text-muted-foreground -ms-3 h-10"
        aria-pressed={showArchived}
        onclick={() => (showArchived = !showArchived)}
      >
        {showArchived ? "Hide" : "Show"} archived ({archivedCount})
      </Button>
    {/if}
    <Button
      variant="ghost"
      class={["text-muted-foreground h-10", archivedCount === 0 && "-ms-3"]}
      onclick={openAddInstitution}
    >
      Add bank or provider
    </Button>
  </div>
</div>

<AccountFormDialog
  bind:open={accountOpen}
  action="?/createAccount"
  institutions={data.institutions}
  defaultInstitutionId={accountInstitutionId}
/>

<InstitutionFormDialog
  bind:open={institutionOpen}
  institution={editingInstitution}
/>

<ConfirmActionDialog
  bind:open={deleteInstitutionOpen}
  title="Delete {deletingInstitution?.name ?? 'bank or provider'}?"
  description={deletingInstitution?.accountCount
    ? "Only a bank or provider without accounts can be deleted. Move or delete its accounts first."
    : "It has no accounts. This cannot be undone."}
  action="?/deleteInstitution"
  fields={{ id: deletingInstitution?.id ?? "" }}
  successMessage="Bank or provider deleted"
/>
