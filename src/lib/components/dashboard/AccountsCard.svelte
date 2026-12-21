<script lang="ts">
  import { resolve } from "$app/paths";
  import { cn } from "$lib/utils";
  import * as Card from "$lib/components/ui/card";
  import { Button } from "$lib/components/ui/button";
  import Amount from "$lib/components/Amount.svelte";
  import InstitutionLogo from "$lib/components/InstitutionLogo.svelte";
  import LandmarkIcon from "@lucide/svelte/icons/landmark";
  import { FULL_SHARE_BPS, formatShare, type ShareBasis } from "$lib/money";
  import type { AccountBalanceView } from "$lib/server/dashboard";

  let {
    accounts,
    basis,
    class: className,
  }: {
    accounts: AccountBalanceView[];
    basis: ShareBasis;
    class?: string;
  } = $props();

  const sorted = $derived(
    [...accounts].sort(
      (a, b) =>
        (a.institution?.name ?? "￿").localeCompare(
          b.institution?.name ?? "￿",
        ) || a.name.localeCompare(b.name),
    ),
  );

  function detail(a: AccountBalanceView) {
    const parts: string[] = [];
    if (a.institution) parts.push(a.institution.name);
    if (a.shareBps < FULL_SHARE_BPS)
      parts.push(`Shared ${formatShare(a.shareBps)}`);
    return parts.join(" · ");
  }
</script>

<Card.Root class={cn("gap-3", className)}>
  <Card.Header>
    <Card.Title class="row-span-2 self-center">
      <h2>Accounts</h2>
    </Card.Title>
    <Card.Action class="self-center">
      <Button variant="ghost" size="sm" href={resolve("/(app)/accounts")}>
        All accounts
      </Button>
    </Card.Action>
  </Card.Header>
  <Card.Content class="@container">
    <ul class="grid gap-x-8 @2xl:grid-cols-2">
      {#each sorted as a (a.id)}
        {@const info = detail(a)}
        <li class="min-w-0 border-b">
          <a
            href={resolve("/(app)/accounts/[id]", { id: a.id })}
            class="hover:bg-accent focus-visible:ring-ring/50 -mx-2 flex min-h-13 items-center gap-3 rounded-md px-2 py-2 outline-none focus-visible:ring-[3px]"
          >
            {#if a.institution}
              <InstitutionLogo institution={a.institution} size="md" />
            {:else}
              <span
                class="bg-muted text-muted-foreground flex size-8 shrink-0 items-center justify-center rounded-md"
                aria-hidden="true"
              >
                <LandmarkIcon class="size-4" />
              </span>
            {/if}
            <span class="min-w-0 flex-1">
              <span class="block text-sm font-medium break-words">
                {a.name}
              </span>
              {#if info}
                <span class="text-muted-foreground block text-xs break-words">
                  {info}
                </span>
              {/if}
            </span>
            {#if a.noData && a.balance === 0}
              <span class="text-muted-foreground text-sm whitespace-nowrap">
                No data yet
              </span>
            {:else}
              <Amount
                value={basis === "share" ? a.shareBalance : a.balance}
                currency={a.currency}
                class="text-sm font-medium"
              />
            {/if}
          </a>
        </li>
      {/each}
    </ul>
  </Card.Content>
</Card.Root>
