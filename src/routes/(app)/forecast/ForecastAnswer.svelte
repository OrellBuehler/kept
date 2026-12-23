<script lang="ts">
  import { resolve } from "$app/paths";
  import * as Card from "$lib/components/ui/card";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu";
  import { Button } from "$lib/components/ui/button";
  import Amount from "$lib/components/Amount.svelte";
  import { usePreferences } from "$lib/preferences.svelte";
  import { cn } from "$lib/utils";
  import ChevronDownIcon from "@lucide/svelte/icons/chevron-down";
  import CircleCheckIcon from "@lucide/svelte/icons/circle-check";
  import InfoIcon from "@lucide/svelte/icons/info";
  import TriangleAlertIcon from "@lucide/svelte/icons/triangle-alert";
  import type { PageData } from "./$types";

  type Forecast = PageData["forecast"];
  type Account = Forecast["accounts"][number];

  const prefs = usePreferences();

  let {
    forecast,
    days,
    suggested,
    onChoosePayer,
  }: {
    forecast: Forecast;
    days: number;
    suggested: number;
    onChoosePayer: (accountId: string) => void;
  } = $props();

  const fixClass = "text-foreground h-10 px-0 underline has-[>svg]:px-0";
  const count = (n: number, noun: string) =>
    `${n} ${noun}${n === 1 ? "" : "s"}`;

  const below = (a: Account) => a.points.find((p) => p.date === a.negativeDate);
  const when = (future: string, now: string, date: string, already: boolean) =>
    date === forecast.from
      ? `${already ? now : future} today`
      : `${future} on ${prefs.date(date)}`;

  const negative = $derived(
    forecast.accounts
      .filter((a) => a.negativeDate !== null)
      .toSorted((a, b) => a.negativeDate!.localeCompare(b.negativeDate!)),
  );
  const underLimit = $derived(
    forecast.accounts
      .filter((a) => a.warning !== null && a.negativeDate === null)
      .toSorted((a, b) => a.warning!.date.localeCompare(b.warning!.date)),
  );
  const atRisk = $derived([...negative, ...underLimit]);
  const withoutBalance = $derived(
    forecast.accounts.filter((a) => !a.hasBalance),
  );
  const noBalances = $derived(
    withoutBalance.length === forecast.accounts.length,
  );
  const unprojected = $derived(
    forecast.unprojectedBills.noDueDate + forecast.unprojectedBills.noAmount,
  );
  const unassigned = $derived(
    forecast.unassigned.map((u) => {
      const bills = forecast.items.filter(
        (i) =>
          i.accountId === null &&
          i.source === "bill" &&
          i.currency === u.currency,
      ).length;
      return {
        ...u,
        what: [
          bills > 0 ? count(bills, "bill") : "",
          u.count > bills ? count(u.count - bills, "planned payment") : "",
        ]
          .filter(Boolean)
          .join(" and "),
        payers: forecast.accounts.filter((a) => a.currency === u.currency),
      };
    }),
  );
  const incomplete = $derived(
    unassigned.length > 0 || unprojected > 0 || withoutBalance.length > 0,
  );
  const hasLimit = $derived(forecast.accounts.some((a) => a.threshold));
  const tone = $derived(
    negative.length > 0
      ? "danger"
      : underLimit.length > 0
        ? "warn"
        : noBalances
          ? "unknown"
          : incomplete
            ? "incomplete"
            : "ok",
  );
</script>

{#snippet notCounted()}
  {#each unassigned as u (u.currency)}
    <div class="flex flex-wrap items-center gap-x-2">
      <p>
        {u.what}
        (<Amount
          value={u.outflow !== 0 ? u.outflow : u.inflow}
          currency={u.currency}
          flow={u.outflow === 0}
        />{#if u.outflow !== 0 && u.inflow !== 0}, <Amount
            value={u.inflow}
            currency={u.currency}
            flow
          />{/if})
        {u.count === 1 ? "is" : "are"} not counted:
        {u.payers.length > 0
          ? "no account chosen"
          : `there is no ${u.currency} account`}.
      </p>
      {#if u.payers.length === 0}
        <Button
          variant="link"
          class={fixClass}
          href={resolve("/(app)/accounts")}
        >
          Add an account
        </Button>
      {:else if u.payers.length === 1}
        <Button
          variant="link"
          class={fixClass}
          onclick={() => onChoosePayer(u.payers[0]!.accountId)}
        >
          Choose paying account
        </Button>
      {:else}
        <DropdownMenu.Root>
          <DropdownMenu.Trigger>
            {#snippet child({ props })}
              <Button {...props} variant="link" class={fixClass}>
                Choose paying account <ChevronDownIcon />
              </Button>
            {/snippet}
          </DropdownMenu.Trigger>
          <DropdownMenu.Content align="start" class="w-64">
            {#each u.payers as a (a.accountId)}
              <DropdownMenu.Item onSelect={() => onChoosePayer(a.accountId)}>
                <span class="min-w-0 break-words">{a.name}</span>
              </DropdownMenu.Item>
            {/each}
          </DropdownMenu.Content>
        </DropdownMenu.Root>
      {/if}
    </div>
  {/each}
  {#if suggested > 0}
    <div class="flex flex-wrap items-center gap-x-2">
      <p>
        {count(suggested, "detected recurring payment")}
        {suggested === 1 ? "is" : "are"} not counted.
      </p>
      <Button
        variant="link"
        class={fixClass}
        href={resolve("/(app)/recurring")}
      >
        {suggested === 1 ? "Check it" : "Check them"}
      </Button>
    </div>
  {/if}
  {#if unprojected > 0}
    <div class="flex flex-wrap items-center gap-x-2">
      <p>
        {count(unprojected, "bill")}
        {unprojected === 1 ? "is" : "are"} not counted: no due date or amount.
      </p>
      <Button variant="link" class={fixClass} href={resolve("/(app)/bills")}>
        Check bills
      </Button>
    </div>
  {/if}
  {#if !noBalances && withoutBalance.length > 0}
    <div class="flex flex-wrap items-center gap-x-2">
      {#if withoutBalance.length === 1}
        <p class="min-w-0 wrap-anywhere">
          {withoutBalance[0]!.name} is not checked: no payments or recorded balance
          yet.
        </p>
        <Button
          variant="link"
          class={fixClass}
          href={resolve("/(app)/accounts/[id]", {
            id: withoutBalance[0]!.accountId,
          })}
        >
          Open account
        </Button>
      {:else}
        <p>
          {withoutBalance.length} accounts are not checked: no payments or recorded
          balance yet.
        </p>
        <Button
          variant="link"
          class={fixClass}
          href={resolve("/(app)/accounts")}
        >
          Open accounts
        </Button>
      {/if}
    </div>
  {/if}
{/snippet}

<Card.Root
  class={cn(
    "gap-3",
    tone === "danger" && "border-destructive/50",
    tone === "warn" && "border-amber-500/50",
  )}
>
  <Card.Content class="grid grid-cols-[minmax(0,1fr)] gap-3">
    <div class="flex items-start gap-3">
      {#if tone === "danger"}
        <TriangleAlertIcon
          class="text-destructive mt-0.5 size-5 shrink-0"
          aria-hidden="true"
        />
      {:else if tone === "warn"}
        <TriangleAlertIcon
          class="mt-0.5 size-5 shrink-0 text-amber-600 dark:text-amber-400"
          aria-hidden="true"
        />
      {:else if tone === "ok"}
        <CircleCheckIcon
          class="mt-0.5 size-5 shrink-0 text-emerald-600 dark:text-emerald-400"
          aria-hidden="true"
        />
      {:else}
        <InfoIcon
          class="text-muted-foreground mt-0.5 size-5 shrink-0"
          aria-hidden="true"
        />
      {/if}
      <div class="grid min-w-0 gap-1">
        <h2
          class="text-lg leading-snug font-semibold text-balance wrap-anywhere"
        >
          {#if negative.length > 0}
            {negative[0]!.name}
            {when(
              "goes below zero",
              "is below zero",
              negative[0]!.negativeDate!,
              negative[0]!.startBalance < 0,
            )}
          {:else if underLimit.length > 0}
            {underLimit[0]!.name}
            {when(
              "drops below your limit",
              "is below your limit",
              underLimit[0]!.warning!.date,
              underLimit[0]!.startBalance < underLimit[0]!.warning!.limit,
            )}
          {:else if noBalances}
            No balances yet
          {:else if incomplete}
            Nothing counted so far goes below zero{hasLimit
              ? " or your limit"
              : ""}
          {:else}
            You stay covered for the next {days} days
          {/if}
        </h2>
        {#if tone === "incomplete"}
          <div class="text-muted-foreground grid text-sm">
            {@render notCounted()}
          </div>
        {:else if atRisk.length === 0}
          <p class="text-muted-foreground text-sm">
            {#if noBalances}
              Import a statement or enter a balance on an account to see whether
              money runs short.
            {:else}
              No account goes below zero or below your limit.
            {/if}
          </p>
        {:else}
          <ul class="text-muted-foreground grid gap-0.5 text-sm wrap-anywhere">
            {#each atRisk as a, i (a.accountId)}
              <li>
                {#if i === 0}
                  Balance that day:
                {:else if a.negativeDate}
                  {a.name}
                  {when(
                    "goes below zero",
                    "is below zero",
                    a.negativeDate,
                    a.startBalance < 0,
                  )}:
                {:else}
                  {a.name}
                  {when(
                    "drops below your limit",
                    "is below your limit",
                    a.warning!.date,
                    a.startBalance < a.warning!.limit,
                  )}:
                {/if}
                {#if a.negativeDate}
                  <Amount value={below(a)!.balance} currency={a.currency} />
                {:else}
                  <Amount value={a.warning!.balance} currency={a.currency} />
                  (limit
                  <Amount
                    value={a.warning!.limit}
                    currency={a.currency}
                    class="text-muted-foreground"
                  />)
                {/if}
              </li>
            {/each}
          </ul>
        {/if}
      </div>
    </div>

    {#if tone !== "incomplete" && (unassigned.length > 0 || suggested > 0 || unprojected > 0 || (!noBalances && withoutBalance.length > 0))}
      <div class="text-muted-foreground grid border-t pt-2 text-sm">
        {@render notCounted()}
      </div>
    {/if}
  </Card.Content>
</Card.Root>
