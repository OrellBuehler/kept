<script lang="ts">
  import Amount from "$lib/components/Amount.svelte";
  import { formatShare, type Minor } from "$lib/money";
  import { PENSION_CURRENCY } from "$lib/pension";
  import type {
    PensionCertificateView,
    PensionUncountedView,
  } from "$lib/pension-types";
  import { usePreferences } from "$lib/preferences.svelte";
  import { roundToTen } from "./view";

  let {
    certificates,
    uncounted,
    conversionBps,
    pillar3aYearly,
    ahv,
  }: {
    /** The certificates the estimate is computed from. */
    certificates: PensionCertificateView[];
    uncounted: PensionUncountedView[];
    conversionBps: number | null;
    pillar3aYearly: Minor;
    /** AHV is part of the estimate. */
    ahv: boolean;
  } = $props();

  const prefs = usePreferences();

  const dates = $derived(
    [...new Set(certificates.map((c) => prefs.date(c.asOf)))].join(" and "),
  );
  const without = $derived(
    uncounted.filter((a) => a.reason === "no_certificate"),
  );
  const emptied = $derived(uncounted.filter((a) => a.reason === "empty"));
  const names = (accounts: PensionUncountedView[]) =>
    accounts.map((a) => a.name).join(", ");
</script>

<section
  class="text-muted-foreground grid gap-1 text-xs"
  aria-labelledby="assumes"
>
  <h2 id="assumes" class="text-sm font-medium">What this assumes</h2>
  <ul class="grid gap-1">
    {#if certificates.length > 0}
      <li>
        From your {certificates.length === 1 ? "certificate" : "certificates"}
        of {dates}. Salary, workload and plan stay the same.
      </li>
    {/if}
    {#if certificates.length > 0 && without.length > 0}
      <li>Not counted, because there is no certificate: {names(without)}.</li>
    {/if}
    {#if emptied.length > 0}
      <li>Not counted, because the balance is zero: {names(emptied)}.</li>
    {/if}
    {#if conversionBps !== null}
      <li>
        Conversion rate {formatShare(conversionBps)}. Your fund can change it;
        0.2 points less is about {Math.round(2_000 / conversionBps)}% less
        pension.
      </li>
    {/if}
    {#if pillar3aYearly > 0}
      <li>
        You keep paying about
        <Amount
          value={roundToTen(pillar3aYearly)}
          currency={PENSION_CURRENCY}
          whole
        />
        a year into pillar 3a, your average of the last years.
      </li>
    {/if}
    <li>
      Before tax and in today's rules. Prices are not adjusted for inflation.
    </li>
    <li>
      Pillar 3a and lump sums are spread to age 90 without return. The pension
      is paid for life.
    </li>
    {#if ahv}
      <li>AHV includes the 13th pension, spread over the year.</li>
    {/if}
  </ul>
</section>
