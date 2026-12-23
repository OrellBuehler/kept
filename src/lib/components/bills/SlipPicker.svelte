<script lang="ts">
  import { resolve } from "$app/paths";
  import CircleIcon from "@lucide/svelte/icons/circle";
  import CircleDotIcon from "@lucide/svelte/icons/circle-dot";
  import Amount from "$lib/components/Amount.svelte";
  import { formatReference } from "$lib/references";
  import type { SlipOption } from "$lib/server/bills/extraction";

  let { slips, documentId }: { slips: SlipOption[]; documentId: string } =
    $props();

  const query = $derived(`document=${encodeURIComponent(documentId)}`);
</script>

<div class="grid gap-2">
  <h2 class="font-medium">This PDF has {slips.length} payment slips</h2>
  <p class="text-muted-foreground text-sm">
    They can be alternatives, such as one full payment or instalments. Pick the
    one this bill is for.
  </p>
  <ul class="bg-card divide-y overflow-hidden rounded-lg border">
    {#each slips as slip (slip.number)}
      <li>
        <a
          href="{resolve('/(app)/bills/new')}?{query}&slip={slip.number}"
          aria-current={slip.selected ? "true" : undefined}
          data-sveltekit-replacestate
          data-sveltekit-reset="false"
          class="hover:bg-muted/50 focus-visible:ring-ring/50 aria-[current]:bg-muted flex items-start gap-3 p-3 outline-none focus-visible:ring-[3px] focus-visible:ring-inset"
        >
          {#if slip.selected}
            <CircleDotIcon class="mt-0.5 size-4 shrink-0" aria-hidden="true" />
          {:else}
            <CircleIcon
              class="text-muted-foreground mt-0.5 size-4 shrink-0"
              aria-hidden="true"
            />
          {/if}
          <span class="grid min-w-0 flex-1 gap-0.5">
            <span class="text-sm font-semibold">
              {#if slip.amount === null}
                No fixed amount
              {:else}
                <Amount value={slip.amount} currency={slip.currency} />
              {/if}
            </span>
            <span class="text-muted-foreground text-xs break-words">
              Page {slip.page} · {slip.creditorName}{slip.message
                ? ` · ${slip.message}`
                : ""}
            </span>
            {#if slip.reference}
              <span class="text-muted-foreground font-mono text-xs break-all">
                {formatReference(slip.reference)}
              </span>
            {/if}
          </span>
          {#if slip.billId}
            <span class="text-muted-foreground shrink-0 text-xs">
              Bill added
            </span>
          {/if}
        </a>
      </li>
    {/each}
  </ul>
</div>
