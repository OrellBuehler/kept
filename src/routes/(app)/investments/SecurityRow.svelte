<script lang="ts">
  import { resolve } from "$app/paths";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu";
  import { Button } from "$lib/components/ui/button";
  import Amount from "$lib/components/Amount.svelte";
  import {
    PRICE_SOURCE_LABELS,
    SECURITY_KIND_LABELS,
  } from "$lib/investment-labels";
  import { usePreferences } from "$lib/preferences.svelte";
  import { formatFixed } from "$lib/quantity";
  import ArrowRightIcon from "@lucide/svelte/icons/arrow-right";
  import ChartLineIcon from "@lucide/svelte/icons/chart-line";
  import MoreHorizontalIcon from "@lucide/svelte/icons/ellipsis";
  import PencilIcon from "@lucide/svelte/icons/pencil";
  import Trash2Icon from "@lucide/svelte/icons/trash-2";
  import type { PageData } from "./$types";

  type Security = PageData["securities"][number];
  type Group = PageData["overview"]["securities"][number];

  let {
    security,
    holding = null,
    onEdit,
    onDelete,
  }: {
    security: Security;
    /** What is held of it; null when nothing is. */
    holding?: Group | null;
    onEdit: (security: Security) => void;
    onDelete: (security: Security) => void;
  } = $props();

  const prefs = usePreferences();

  const qty = (v: Parameters<typeof formatFixed>[0]) =>
    formatFixed(v, prefs.locale);
  const unit = (v: Parameters<typeof formatFixed>[0]) =>
    formatFixed(v, prefs.locale, 2);

  const priceNote = $derived(
    holding
      ? `Price of ${prefs.date(holding.priceDate)}, ${PRICE_SOURCE_LABELS[holding.priceSource]}`
      : null,
  );
</script>

<li class="grid grid-cols-[minmax(0,1fr)] gap-1 py-2">
  <div class="flex items-center gap-2">
    <a
      href="{resolve('/(app)/investments')}?prices={security.id}"
      data-sveltekit-reset="false"
      class="focus-visible:ring-ring/50 hover:bg-muted/50 -ms-2 flex min-h-10 min-w-0 flex-1 flex-col justify-center rounded-md px-2 outline-none focus-visible:ring-[3px]"
    >
      <span class="font-medium break-words">{security.name}</span>
      {#if holding}
        <span class="text-muted-foreground text-xs">
          {qty(holding.quantity)} × {unit(holding.price)}
          {holding.currency}
          <span class="max-sm:hidden">· {priceNote}</span>
        </span>
      {:else}
        <span class="text-muted-foreground text-xs">
          {SECURITY_KIND_LABELS[security.kind]} · {security.currency}
        </span>
      {/if}
    </a>
    {#if holding}
      <div class="shrink-0 text-end text-sm">
        {#each holding.totals as t (t.currency)}
          <div class="font-medium">
            <Amount value={t.value} currency={t.currency} />
          </div>
          <div class="text-xs">
            {#if t.estimated}
              <span class="text-muted-foreground">gain unknown</span>
            {:else}
              <Amount value={t.gain} currency={t.currency} flow />
            {/if}
          </div>
        {/each}
      </div>
    {/if}
    <DropdownMenu.Root>
      <DropdownMenu.Trigger>
        {#snippet child({ props })}
          <Button
            {...props}
            variant="ghost"
            size="icon"
            class="-me-2"
            aria-label="Actions for {security.name}"
          >
            <MoreHorizontalIcon />
          </Button>
        {/snippet}
      </DropdownMenu.Trigger>
      <DropdownMenu.Content align="end" class="w-64">
        <DropdownMenu.Label class="text-muted-foreground text-xs font-normal">
          <span class="block">
            {SECURITY_KIND_LABELS[security.kind]} · {security.currency}
          </span>
          {#if security.isin}
            <span class="block font-mono">{security.isin}</span>
          {/if}
          {#if security.symbol}
            <span class="block font-mono">{security.symbol}</span>
          {/if}
          {#if priceNote}<span class="block">{priceNote}</span>{/if}
        </DropdownMenu.Label>
        <DropdownMenu.Separator />
        <DropdownMenu.Item>
          {#snippet child({ props })}
            <a
              {...props}
              href="{resolve('/(app)/investments')}?prices={security.id}"
              data-sveltekit-reset="false"
            >
              <ChartLineIcon /> Price history
            </a>
          {/snippet}
        </DropdownMenu.Item>
        <DropdownMenu.Item onSelect={() => onEdit(security)}>
          <PencilIcon /> Edit
        </DropdownMenu.Item>
        {#each holding?.positions ?? [] as p (p.accountId)}
          <DropdownMenu.Item>
            {#snippet child({ props })}
              <a
                {...props}
                href={resolve("/(app)/accounts/[id]", { id: p.accountId })}
              >
                <ArrowRightIcon />
                <span class="min-w-0 break-words">
                  Trades in {p.accountName}
                </span>
              </a>
            {/snippet}
          </DropdownMenu.Item>
        {/each}
        {#if !holding}
          <DropdownMenu.Item
            variant="destructive"
            onSelect={() => onDelete(security)}
          >
            <Trash2Icon /> Delete
          </DropdownMenu.Item>
        {/if}
      </DropdownMenu.Content>
    </DropdownMenu.Root>
  </div>

  {#if holding && holding.positions.length > 1}
    <ul class="text-muted-foreground grid gap-1 border-s ps-3 text-xs">
      {#each holding.positions as p (p.accountId)}
        <li class="flex items-baseline justify-between gap-3">
          <span class="min-w-0 break-words">
            <a
              href={resolve("/(app)/accounts/[id]", { id: p.accountId })}
              class="hover:text-foreground underline-offset-2 hover:underline"
            >
              {p.accountName}
            </a>
            {#if p.institutionName}· {p.institutionName}{/if}
            · {qty(p.quantity)}
          </span>
          <span class="shrink-0">
            <Amount value={p.value} currency={p.accountCurrency} />
            {#if !p.estimated}
              <Amount value={p.gain} currency={p.accountCurrency} flow />
            {/if}
          </span>
        </li>
      {/each}
    </ul>
  {/if}
</li>
