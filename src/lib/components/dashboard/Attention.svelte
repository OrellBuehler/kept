<script lang="ts">
  import type { Component } from "svelte";
  import { enhance } from "$app/forms";
  import { resolve } from "$app/paths";
  import { toast } from "svelte-sonner";
  import { cn } from "$lib/utils";
  import * as Card from "$lib/components/ui/card";
  import { Button } from "$lib/components/ui/button";
  import { Spinner } from "$lib/components/ui/spinner";
  import Amount from "$lib/components/Amount.svelte";
  import { submitHandler } from "$lib/form-submit";
  import { isSpendingAccount } from "$lib/ledger-types";
  import { minor, type Minor } from "$lib/money";
  import { usePreferences } from "$lib/preferences.svelte";
  import { daysAhead, type CancelDeadline } from "$lib/recurring-types";
  import type {
    AccountBalanceView,
    BillBucket,
    Dashboard,
  } from "$lib/server/dashboard";
  import type { negativeBalanceAlerts } from "$lib/server/forecast";
  import type { listNeedsAmount } from "$lib/server/transfers/manual";
  import ArrowLeftRightIcon from "@lucide/svelte/icons/arrow-left-right";
  import CalendarClockIcon from "@lucide/svelte/icons/calendar-clock";
  import ChevronRightIcon from "@lucide/svelte/icons/chevron-right";
  import ClockIcon from "@lucide/svelte/icons/clock";
  import LinkIcon from "@lucide/svelte/icons/link-2";
  import QrCodeIcon from "@lucide/svelte/icons/qr-code";
  import TriangleAlertIcon from "@lucide/svelte/icons/triangle-alert";
  import UploadIcon from "@lucide/svelte/icons/upload";

  let {
    dashboard: d,
    forecastAlerts,
    needsAmount,
    cancelDeadlines = [],
    includeEmptyAccounts = true,
    class: className,
  }: {
    dashboard: Dashboard;
    forecastAlerts: Awaited<ReturnType<typeof negativeBalanceAlerts>>;
    needsAmount: Awaited<ReturnType<typeof listNeedsAmount>>;
    cancelDeadlines?: CancelDeadline[];
    includeEmptyAccounts?: boolean;
    class?: string;
  } = $props();

  const MOBILE_LIMIT = 3;

  const prefs = usePreferences();

  let checking = $state<string | null>(null);
  let expanded = $state(false);

  type LinkItem = {
    kind: "link";
    key: string;
    icon: Component;
    tone: string;
    text: string;
    href: string;
    amounts?: { value: Minor; currency: string }[];
    action?: string;
  };
  type StaleItem = {
    kind: "stale";
    key: string;
    account: AccountBalanceView;
  };

  const DANGER = "text-destructive";
  const WARNING = "text-amber-600 dark:text-amber-400";
  const NEUTRAL = "text-muted-foreground";

  function plural(n: number, one: string, many = `${one}s`) {
    return `${n} ${n === 1 ? one : many}`;
  }

  const DAY_MS = 86_400_000;
  function daysBetween(fromIso: string, toIso: string) {
    return Math.round(
      (Date.parse(`${toIso}T00:00:00Z`) - Date.parse(`${fromIso}T00:00:00Z`)) /
        DAY_MS,
    );
  }

  function staleText(a: AccountBalanceView) {
    if (
      a.lastImportAt !== null &&
      a.lastCheckedAt !== null &&
      a.lastCheckedAt > a.lastImportAt &&
      a.staleDays !== null
    ) {
      return `last checked ${plural(a.staleDays, "day")} ago`;
    }
    if (a.lastImportAt !== null && a.staleDays !== null) {
      return `last import ${plural(a.staleDays, "day")} ago`;
    }
    if (a.lastSnapshotDate) {
      return `last balance ${plural(daysBetween(a.lastSnapshotDate, d.today), "day")} ago`;
    }
    return "no recent data";
  }

  function bucketAmounts(bucket: BillBucket) {
    return bucket.totals
      .filter((t) => t.amount !== 0 || bucket.totals.length === 1)
      .map((t) => ({ value: t.amount, currency: t.currency }));
  }

  const transferTargets = $derived.by(() => {
    const targets: { id: string; name: string; count: number }[] = [];
    for (const n of needsAmount) {
      const t = targets.find((x) => x.id === n.targetAccountId);
      if (t) t.count += 1;
      else
        targets.push({
          id: n.targetAccountId,
          name: n.targetAccountName,
          count: 1,
        });
    }
    return targets;
  });

  const items = $derived.by(() => {
    const list: (LinkItem | StaleItem)[] = [];

    for (const alert of forecastAlerts) {
      list.push({
        kind: "link",
        key: `forecast-${alert.accountId}`,
        icon: TriangleAlertIcon,
        tone: DANGER,
        text: `${alert.name} below zero on ${prefs.date(alert.date)}`,
        href: resolve("/(app)/forecast"),
        amounts: [{ value: minor(alert.balance), currency: alert.currency }],
      });
    }

    const overdue = d.bills.overdue;
    if (overdue.count > 0) {
      const open = overdue.openAmountCount;
      list.push({
        kind: "link",
        key: "overdue",
        icon: TriangleAlertIcon,
        tone: DANGER,
        text: `${plural(overdue.count, "bill")} overdue${open > 0 ? ` (${open} without amount)` : ""}`,
        href: `${resolve("/(app)/bills")}?status=overdue`,
        amounts: bucketAmounts(overdue),
      });
    }

    for (const c of cancelDeadlines) {
      list.push({
        kind: "link",
        key: `cancel-${c.seriesId}`,
        icon: CalendarClockIcon,
        tone: WARNING,
        text: `Cancel ${c.name} by ${prefs.date(c.cancelBy)}, ${daysAhead(c.inDays)}`,
        href: `${resolve("/(app)/recurring")}#series-${c.seriesId}`,
      });
    }

    for (const t of transferTargets) {
      list.push({
        kind: "link",
        key: `transfer-${t.id}`,
        icon: ArrowLeftRightIcon,
        tone: WARNING,
        text: `${plural(t.count, "transfer")} to ${t.name} ${t.count === 1 ? "needs" : "need"} the amount received`,
        href: resolve("/(app)/accounts/[id]", { id: t.id }),
        action: "Enter",
      });
    }

    const matches = d.bills.unmatchedSuggestions;
    if (matches > 0) {
      list.push({
        kind: "link",
        key: "matches",
        icon: LinkIcon,
        tone: WARNING,
        text: `${plural(matches, "payment")} to link to a bill`,
        href: resolve("/(app)/bills"),
        action: "Review",
      });
    }

    // The counts cannot be paired up, and a payment waiting to be confirmed is
    // in both, so this only shows when there is more than the matches explain.
    if (d.unmatched.count > matches) {
      list.push({
        kind: "link",
        key: "unmatched",
        icon: QrCodeIcon,
        tone: WARNING,
        text: `${plural(d.unmatched.count, "payment")} with a QR reference ${d.unmatched.count === 1 ? "isn't" : "aren't"} linked to a bill`,
        href: resolve("/(app)/bills"),
        action: "Check",
      });
    }

    for (const account of d.accounts) {
      if (account.stale && !account.noData) {
        list.push({ kind: "stale", key: `stale-${account.id}`, account });
      }
    }

    if (includeEmptyAccounts) {
      for (const a of d.accounts) {
        if (!a.noData || a.balance !== 0) continue;
        const spending = isSpendingAccount(a.type);
        list.push({
          kind: "link",
          key: `empty-${a.id}`,
          icon: UploadIcon,
          tone: NEUTRAL,
          text: spending
            ? `${a.name} has no payments or balance yet`
            : `${a.name} has no balance yet`,
          href: spending
            ? `${resolve("/(app)/import")}?account=${a.id}`
            : resolve("/(app)/accounts/[id]", { id: a.id }),
          action: spending ? "Import statement" : "Enter balance",
        });
      }
    }

    return list;
  });

  const collapsible = $derived(items.length > MOBILE_LIMIT + 1);
</script>

{#if items.length > 0}
  <Card.Root class={cn("gap-0 overflow-hidden py-0", className)}>
    <Card.Header class="gap-0 px-4 py-3">
      <Card.Title><h2>Needs attention</h2></Card.Title>
    </Card.Header>
    <ul class="divide-y border-t" id="attention-list">
      {#each items as item, i (item.key)}
        <li
          class={cn(
            collapsible && !expanded && i >= MOBILE_LIMIT && "max-sm:hidden",
          )}
        >
          {#if item.kind === "link"}
            <!-- eslint-disable svelte/no-navigation-without-resolve -->
            <a
              href={item.href}
              class="hover:bg-accent focus-visible:ring-ring/50 flex min-h-11 items-center gap-3 px-4 py-2 outline-none focus-visible:ring-[3px] focus-visible:ring-inset"
            >
              <!-- eslint-enable svelte/no-navigation-without-resolve -->
              <item.icon
                class={cn("size-4 shrink-0", item.tone)}
                aria-hidden="true"
              />
              <span class="min-w-0 flex-1 text-sm break-words">
                {item.text}
              </span>
              {#if item.amounts}
                <span class="flex flex-col items-end text-sm font-medium">
                  {#each item.amounts as amount (amount.currency)}
                    <Amount value={amount.value} currency={amount.currency} />
                  {/each}
                </span>
              {:else if item.action}
                <span class="text-sm font-medium whitespace-nowrap">
                  {item.action}
                </span>
              {/if}
              <ChevronRightIcon
                class="text-muted-foreground size-4 shrink-0"
                aria-hidden="true"
              />
            </a>
          {:else}
            {@const a = item.account}
            {@const byBalance =
              a.lastImportAt === null && a.lastSnapshotDate !== null}
            {@const action = byBalance ? "Enter balance" : "Import statement"}
            <div
              class="flex min-h-11 flex-wrap items-center gap-x-3 gap-y-1.5 px-4 py-2"
            >
              <ClockIcon
                class={cn("size-4 shrink-0", WARNING)}
                aria-hidden="true"
              />
              <p class="min-w-0 flex-1 basis-48 text-sm break-words">
                {a.name}: {staleText(a)}
              </p>
              <div class="ms-auto flex flex-wrap gap-2">
                <Button
                  variant="outline"
                  size="sm"
                  class="h-9 sm:h-8"
                  href={byBalance
                    ? resolve("/(app)/accounts/[id]", { id: a.id })
                    : `${resolve("/(app)/import")}?account=${a.id}`}
                  aria-label="{action} for {a.name}"
                >
                  {action}
                </Button>
                {#if a.lastImportAt !== null}
                  <form
                    method="POST"
                    action="?/markChecked"
                    use:enhance={submitHandler({
                      setPending: (v) => (checking = v ? a.id : null),
                      setErrors: (e) => {
                        const message = Object.values(e).flat()[0];
                        if (message) toast.error(message);
                      },
                      successMessage: `${a.name} marked as up to date`,
                    })}
                  >
                    <input type="hidden" name="accountId" value={a.id} />
                    <Button
                      type="submit"
                      variant="ghost"
                      size="sm"
                      class="h-9 sm:h-8"
                      disabled={checking === a.id}
                      title="The account is up to date: there was nothing to import."
                      aria-label="No new payments on {a.name}"
                    >
                      {#if checking === a.id}<Spinner />{/if}
                      No new payments
                    </Button>
                  </form>
                {/if}
              </div>
            </div>
          {/if}
        </li>
      {/each}
    </ul>
    {#if collapsible}
      <Button
        variant="ghost"
        class="h-10 w-full rounded-none border-t sm:hidden"
        aria-expanded={expanded}
        aria-controls="attention-list"
        onclick={() => (expanded = !expanded)}
      >
        {expanded ? "Show less" : `Show ${items.length - MOBILE_LIMIT} more`}
      </Button>
    {/if}
  </Card.Root>
{/if}
