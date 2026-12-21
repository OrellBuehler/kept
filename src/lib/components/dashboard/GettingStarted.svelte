<script lang="ts">
  import { resolve } from "$app/paths";
  import { cn } from "$lib/utils";
  import * as Card from "$lib/components/ui/card";
  import { Button } from "$lib/components/ui/button";
  import CheckIcon from "@lucide/svelte/icons/check";
  import type { Dashboard } from "$lib/server/dashboard";

  let { dashboard: d }: { dashboard: Dashboard } = $props();

  const single = $derived(d.accounts.length === 1 ? d.accounts[0] : undefined);
  const hasData = $derived(
    d.accounts.some((a) => !a.noData || a.balance !== 0),
  );
  const hasBill = $derived(
    d.bills.upcoming.length > 0 ||
      d.bills.overdue.count > 0 ||
      d.bills.dueSoon.count > 0 ||
      d.bills.awaitingRefund.count > 0,
  );

  const steps = $derived([
    {
      title: "Add an account",
      text: "A bank account, savings, cash or pension.",
      done: d.accounts.length > 0,
      action: "Add account",
      href: resolve("/(app)/accounts"),
      extra: null,
    },
    {
      title: "Import a statement or enter a balance",
      text: "A file from your e-banking, or just today's balance.",
      done: hasData,
      action: "Import statement",
      href: single
        ? `${resolve("/(app)/import")}?account=${single.id}`
        : resolve("/(app)/import"),
      extra:
        d.accounts.length === 0
          ? null
          : {
              label: "Enter a balance",
              href: single
                ? resolve("/(app)/accounts/[id]", { id: single.id })
                : resolve("/(app)/accounts"),
            },
    },
    {
      title: "Add a bill",
      text: "Upload a QR-bill and Kept notices when it is paid.",
      done: hasBill,
      action: "Add bill",
      href: resolve("/(app)/bills/new"),
      extra: null,
    },
  ]);

  const next = $derived(steps.findIndex((s) => !s.done));
</script>

<Card.Root class="gap-4">
  <Card.Header>
    <Card.Title><h2>Get started</h2></Card.Title>
    <Card.Description>
      Three steps, then this page shows where your money stands.
    </Card.Description>
  </Card.Header>
  <Card.Content>
    <ol class="divide-y">
      {#each steps as step, i (step.title)}
        <li class="flex gap-3 py-4 first:pt-0 last:pb-0">
          <span
            class={cn(
              "flex size-7 shrink-0 items-center justify-center rounded-full border text-sm font-medium",
              step.done && "bg-primary text-primary-foreground border-primary",
              i === next && "border-primary text-primary border-2",
            )}
            aria-hidden="true"
          >
            {#if step.done}<CheckIcon class="size-4" />{:else}{i + 1}{/if}
          </span>
          <div class="min-w-0 flex-1 space-y-2">
            <div>
              <h3
                class={cn(
                  "text-sm font-medium",
                  step.done && "text-muted-foreground line-through",
                )}
              >
                {step.title}
                {#if step.done}<span class="sr-only">(done)</span>{/if}
              </h3>
              {#if !step.done}
                <p class="text-muted-foreground text-sm">{step.text}</p>
              {/if}
            </div>
            {#if !step.done}
              <div class="flex flex-wrap gap-2">
                <Button
                  variant={i === next ? "default" : "outline"}
                  href={step.href}
                >
                  {step.action}
                </Button>
                {#if step.extra}
                  <Button variant="ghost" href={step.extra.href}>
                    {step.extra.label}
                  </Button>
                {/if}
              </div>
            {/if}
          </div>
        </li>
      {/each}
    </ol>
  </Card.Content>
</Card.Root>
