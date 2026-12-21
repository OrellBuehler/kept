<script lang="ts">
  import { resolve } from "$app/paths";
  import * as Card from "$lib/components/ui/card";
  import Amount from "$lib/components/Amount.svelte";
  import { usePreferences } from "$lib/preferences.svelte";
  import { cn } from "$lib/utils";
  import CircleCheckIcon from "@lucide/svelte/icons/circle-check";
  import InfoIcon from "@lucide/svelte/icons/info";
  import TriangleAlertIcon from "@lucide/svelte/icons/triangle-alert";
  import type { PageData } from "./$types";

  type Forecast = PageData["forecast"];
  type Account = Forecast["accounts"][number];

  const prefs = usePreferences();

  let { forecast, days }: { forecast: Forecast; days: number } = $props();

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
  const noBalances = $derived(forecast.accounts.every((a) => !a.hasBalance));
  const unprojected = $derived(
    forecast.unprojectedBills.noDueDate + forecast.unprojectedBills.noAmount,
  );
  const tone = $derived(
    negative.length > 0
      ? "danger"
      : underLimit.length > 0
        ? "warn"
        : noBalances
          ? "unknown"
          : "ok",
  );
</script>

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
          {:else}
            You stay covered for the next {days} days
          {/if}
        </h2>
        {#if atRisk.length === 0}
          <p class="text-muted-foreground text-sm">
            {#if noBalances}
              Import payments or enter a balance on an account to see whether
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

    {#if unprojected > 0 || forecast.unassigned.length > 0}
      <div class="text-muted-foreground grid gap-1 border-t pt-3 text-xs">
        {#if unprojected > 0}
          <p>
            {unprojected}
            {unprojected === 1 ? "unpaid bill has" : "unpaid bills have"} no due date
            or amount and {unprojected === 1 ? "is" : "are"} not counted.
            <a
              href={resolve("/(app)/bills")}
              class="text-foreground underline underline-offset-2"
            >
              Check bills
            </a>
          </p>
        {/if}
        {#each forecast.unassigned as u (u.currency)}
          <p>
            {u.count}
            {u.count === 1 ? "payment has" : "payments have"} no account and
            {u.count === 1 ? "is" : "are"} not counted (<Amount
              value={u.outflow}
              currency={u.currency}
            /> out,
            <Amount value={u.inflow} currency={u.currency} flow /> in). Choose a default
            paying account in an account's forecast settings.
          </p>
        {/each}
      </div>
    {/if}
  </Card.Content>
</Card.Root>
