<script lang="ts">
  import * as Card from "$lib/components/ui/card";
  import { Button } from "$lib/components/ui/button";
  import Amount from "$lib/components/Amount.svelte";
  import { PENSION_CURRENCY } from "$lib/pension";
  import type { PensionPageData } from "$lib/pension-types";
  import { usePreferences } from "$lib/preferences.svelte";
  import { roundToTen } from "./view";

  let {
    profile,
    ahv,
    spending,
    onEdit,
  }: {
    profile: PensionPageData["profile"];
    ahv: PensionPageData["ahv"];
    spending: PensionPageData["spending"];
    onEdit: () => void;
  } = $props();

  const prefs = usePreferences();
  const currency = PENSION_CURRENCY;
</script>

<Card.Root>
  <Card.Header class="flex flex-wrap items-center justify-between gap-2">
    <Card.Title><h2>You</h2></Card.Title>
    <Button
      variant="outline"
      size="sm"
      class="max-sm:h-10"
      aria-label="Edit your details"
      onclick={onEdit}
    >
      Edit
    </Button>
  </Card.Header>
  <Card.Content>
    <dl class="grid gap-1 text-sm">
      <div class="flex flex-wrap justify-between gap-x-4">
        <dt class="text-muted-foreground">Birth month</dt>
        <dd class="ms-auto text-end">
          {profile.birthMonth
            ? prefs.month(profile.birthMonth)
            : "Not filled in"}
        </dd>
      </div>
      <div class="flex flex-wrap justify-between gap-x-4">
        <dt class="text-muted-foreground">AHV pension at 65</dt>
        <dd class="ms-auto text-end">
          {#if profile.ahvSource === "none"}
            None
          {:else if ahv}
            <Amount value={ahv.monthly} {currency} /> a month
            <span class="text-muted-foreground block">
              {profile.ahvSource === "estimate"
                ? "Estimated"
                : "Official projection"}, without the 13th
            </span>
          {:else}
            Not filled in
          {/if}
        </dd>
      </div>
      <div class="flex flex-wrap justify-between gap-x-4">
        <dt class="text-muted-foreground">Monthly spending</dt>
        <dd class="ms-auto text-end">
          {#if spending}
            <Amount
              value={spending.own
                ? spending.monthly
                : roundToTen(spending.monthly)}
              {currency}
              whole={!spending.own}
            />
            <span class="text-muted-foreground block">
              {spending.own ? "Your figure" : "Your average of up to 12 months"}
            </span>
          {:else}
            Not filled in
          {/if}
        </dd>
      </div>
    </dl>
  </Card.Content>
</Card.Root>
