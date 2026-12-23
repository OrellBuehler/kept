<script lang="ts">
  import { resolve } from "$app/paths";
  import * as Card from "$lib/components/ui/card";
  import { Button } from "$lib/components/ui/button";
  import Amount from "$lib/components/Amount.svelte";
  import Disclosure from "$lib/components/app/disclosure.svelte";
  import { formatShare, type Minor } from "$lib/money";
  import { PENSION_CURRENCY } from "$lib/pension";
  import {
    CERTIFICATE_PROBLEMS,
    type PensionCertificateView,
  } from "$lib/pension-types";
  import { usePreferences } from "$lib/preferences.svelte";
  import PlusIcon from "@lucide/svelte/icons/plus";

  let {
    certificates,
    current,
    onAdd,
    onEdit,
    onDelete,
  }: {
    certificates: PensionCertificateView[];
    /** The ids the estimate is computed from. */
    current: string[];
    onAdd: () => void;
    onEdit: (certificate: PensionCertificateView) => void;
    onDelete: (certificate: PensionCertificateView) => void;
  } = $props();

  const prefs = usePreferences();
  const currency = PENSION_CURRENCY;

  interface Row {
    label: string;
    amount?: Minor;
    text?: string;
    /** The yearly pension that goes with the savings at an earlier age. */
    yearly?: Minor;
  }

  function rowsOf(c: PensionCertificateView): Row[] {
    const rows: Row[] = [
      { label: "Savings today", amount: c.savings },
      { label: "Projected savings at 65", amount: c.projected },
      { label: "Projection interest", text: formatShare(c.interestBps) },
      c.yearlyPension === null
        ? { label: "Yearly pension at 65", text: "None, capital only" }
        : { label: "Yearly pension at 65", amount: c.yearlyPension },
    ];
    if (c.maxBuyIn !== null) {
      rows.push({ label: "Maximum buy-in", amount: c.maxBuyIn });
    }
    if (c.homeWithdrawal !== null) {
      rows.push({ label: "Withdrawn for a home", amount: c.homeWithdrawal });
    }
    for (const e of c.early) {
      rows.push({
        label: `Retiring at ${e.age}`,
        amount: e.capital,
        yearly: e.yearlyPension ?? undefined,
      });
    }
    return rows;
  }

  const newest = $derived(certificates.filter((c) => current.includes(c.id)));
  const earlier = $derived(certificates.filter((c) => !current.includes(c.id)));
</script>

{#snippet actions(c: PensionCertificateView)}
  <div class="flex gap-1">
    <Button
      variant="outline"
      size="sm"
      class="max-sm:h-10"
      aria-label="Edit certificate of {c.accountName}, {prefs.date(c.asOf)}"
      onclick={() => onEdit(c)}
    >
      Edit
    </Button>
    <Button
      variant="ghost"
      size="sm"
      class="max-sm:h-10"
      aria-label="Delete certificate of {c.accountName}, {prefs.date(c.asOf)}"
      onclick={() => onDelete(c)}
    >
      Delete
    </Button>
  </div>
{/snippet}

{#snippet problem(c: PensionCertificateView)}
  {#if c.problem}
    <p class="text-destructive text-sm">{CERTIFICATE_PROBLEMS[c.problem]}</p>
  {/if}
{/snippet}

<Card.Root>
  <Card.Header class="flex flex-wrap items-center justify-between gap-2">
    <Card.Title>
      <h2>{newest.length > 1 ? "Your certificates" : "Your certificate"}</h2>
    </Card.Title>
    <Button variant="outline" size="sm" class="max-sm:h-10" onclick={onAdd}>
      <PlusIcon /> Add new certificate
    </Button>
  </Card.Header>
  <Card.Content class="grid grid-cols-[minmax(0,1fr)] gap-4">
    {#each newest as c (c.id)}
      <section class="grid gap-2 border-t pt-3">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <h3 class="min-w-0 text-sm wrap-anywhere">
            <a
              class="focus-visible:ring-ring/50 rounded-sm font-medium underline-offset-4 outline-none hover:underline focus-visible:ring-[3px]"
              href={resolve("/(app)/accounts/[id]", { id: c.accountId })}
            >
              {c.accountName}
            </a>
            <span class="text-muted-foreground block">
              As of {prefs.date(c.asOf)}
            </span>
          </h3>
          {@render actions(c)}
        </div>
        {@render problem(c)}
        <dl class="grid gap-1 text-sm">
          {#each rowsOf(c) as row (row.label)}
            <div class="flex flex-wrap justify-between gap-x-4">
              <dt class="text-muted-foreground">{row.label}</dt>
              <dd class="ms-auto text-end tabular-nums">
                {#if row.amount !== undefined}
                  <Amount value={row.amount} {currency} />
                {:else}
                  {row.text}
                {/if}
                {#if row.yearly !== undefined}
                  <span class="text-muted-foreground block">
                    <Amount value={row.yearly} {currency} /> a year
                  </span>
                {/if}
              </dd>
            </div>
          {/each}
        </dl>
      </section>
    {/each}

    {#if newest.length > 1}
      <p class="text-muted-foreground text-sm">
        All of these count. Have you left one of the funds? Archive its account.
      </p>
    {/if}

    {#if earlier.length > 0}
      <Disclosure
        title="{earlier.length} {newest.length === 0
          ? ''
          : 'earlier '}{earlier.length === 1 ? 'certificate' : 'certificates'}"
        open={newest.length === 0 || earlier.some((c) => c.problem !== null)}
        class="border-t pt-2"
      >
        <ul class="grid divide-y">
          {#each earlier as c (c.id)}
            <li class="grid gap-1 py-2">
              <div class="flex flex-wrap items-center justify-between gap-2">
                <p class="min-w-0 text-sm wrap-anywhere">
                  {c.accountName}
                  <span class="text-muted-foreground block">
                    As of {prefs.date(c.asOf)} ·
                    <Amount value={c.savings} {currency} />
                  </span>
                </p>
                {@render actions(c)}
              </div>
              {@render problem(c)}
            </li>
          {/each}
        </ul>
      </Disclosure>
    {/if}
  </Card.Content>
</Card.Root>
