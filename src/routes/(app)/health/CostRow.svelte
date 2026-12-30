<script lang="ts">
  import { enhance } from "$app/forms";
  import { resolve } from "$app/paths";
  import { toast } from "svelte-sonner";
  import Amount from "$lib/components/Amount.svelte";
  import { Button } from "$lib/components/ui/button";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu";
  import { Spinner } from "$lib/components/ui/spinner";
  import { submitHandler } from "$lib/form-submit";
  import { HEALTH_CURRENCY } from "$lib/health";
  import { minor } from "$lib/money";
  import { usePreferences } from "$lib/preferences.svelte";
  import EllipsisIcon from "@lucide/svelte/icons/ellipsis";
  import FileTextIcon from "@lucide/svelte/icons/file-text";
  import PencilIcon from "@lucide/svelte/icons/pencil";
  import ReceiptIcon from "@lucide/svelte/icons/receipt";
  import Trash2Icon from "@lucide/svelte/icons/trash-2";
  import UndoIcon from "@lucide/svelte/icons/undo-2";
  import type { HealthCost, HealthPayment } from "./types";

  let {
    cost,
    person,
    refund,
    onEdit,
    onStatement,
    onRemoveStatement,
    onDelete,
  }: {
    cost: HealthCost;
    /** Null when there is only one. */
    person: string | null;
    /** The payment that brought the refund. */
    refund: HealthPayment | undefined;
    onEdit: () => void;
    onStatement: () => void;
    onRemoveStatement: () => void;
    onDelete: () => void;
  } = $props();

  const prefs = usePreferences();
  const currency = HEALTH_CURRENCY;
  const own = $derived(
    minor(cost.franchisePart + cost.coPayment + cost.notCovered),
  );
  const settled = $derived(!cost.estimated && cost.coverage !== "none");
  let pending = $state(false);
</script>

<li class="grid grid-cols-[minmax(0,1fr)] gap-2 py-3 first:pt-0 last:pb-0">
  <div class="flex items-start gap-2">
    <div class="min-w-0 flex-1">
      <div class="flex items-baseline justify-between gap-3">
        <h3 class="min-w-0 font-medium wrap-anywhere">{cost.provider}</h3>
        <Amount value={cost.amount} {currency} class="font-medium" />
      </div>
      <p class="text-muted-foreground text-xs">
        {prefs.date(cost.treatmentDate)}{person ? ` · ${person}` : ""}{cost.note
          ? ` · ${cost.note}`
          : ""}
      </p>
      <p class="mt-1 text-sm">
        {#if cost.status === "to_submit" || cost.status === "submitted"}
          {cost.submittedOn
            ? `Sent on ${prefs.date(cost.submittedOn)}`
            : "Not sent to the insurer yet"}{#if cost.refund === null}{:else if cost.refund > 0},
            about <Amount value={cost.refund} {currency} /> back
          {:else}, counts towards the franchise{/if}
        {:else if cost.status === "at_insurer"}
          Paid by the insurer{#if cost.refund !== null && own > 0}, your part is
            about <Amount value={own} {currency} />{/if}
        {:else if cost.status === "refund_due"}
          <span class="font-medium text-amber-700 dark:text-amber-400">
            <Amount value={cost.refund ?? minor(0)} {currency} /> to come
          </span>
        {:else if cost.status === "refunded"}
          <span class="text-emerald-700 dark:text-emerald-400">
            <Amount value={cost.refund ?? minor(0)} {currency} /> refunded{refund
              ? ` on ${prefs.date(refund.date)}`
              : ""}
          </span>
        {:else if cost.coverage === "none"}
          Not insured
        {:else if cost.status === "settled" && own < cost.amount}
          Paid by the insurer, your part is <Amount value={own} {currency} />
        {:else}
          No refund, you carry it all
        {/if}
      </p>
      {#if settled && own > 0}
        <p class="text-muted-foreground text-xs">
          {#if cost.franchisePart > 0}
            <span class="me-2 inline-block">
              Franchise <Amount value={cost.franchisePart} {currency} />
            </span>
          {/if}
          {#if cost.coPayment > 0}
            <span class="me-2 inline-block">
              Co-payment <Amount value={cost.coPayment} {currency} />
            </span>
          {/if}
          {#if cost.notCovered > 0}
            <span class="inline-block">
              Not covered <Amount value={cost.notCovered} {currency} />
            </span>
          {/if}
        </p>
      {/if}
    </div>
    <DropdownMenu.Root>
      <DropdownMenu.Trigger id="cost-actions-{cost.id}">
        {#snippet child({ props })}
          <Button
            {...props}
            variant="ghost"
            size="icon"
            class="-my-1 -me-2 max-sm:size-10"
            aria-label="Actions for {cost.provider}, {prefs.date(
              cost.treatmentDate,
            )}"
          >
            <EllipsisIcon />
          </Button>
        {/snippet}
      </DropdownMenu.Trigger>
      <DropdownMenu.Content align="end" class="w-56">
        <DropdownMenu.Item onSelect={onEdit}>
          <PencilIcon /> Edit
        </DropdownMenu.Item>
        {#if cost.coverage !== "none"}
          <DropdownMenu.Item onSelect={onStatement}>
            <FileTextIcon />
            {settled ? "Change statement" : "Enter statement"}
          </DropdownMenu.Item>
        {/if}
        {#if settled}
          <DropdownMenu.Item onSelect={onRemoveStatement}>
            <UndoIcon /> Remove statement
          </DropdownMenu.Item>
        {/if}
        {#if cost.billId}
          {@const billId = cost.billId}
          <DropdownMenu.Item>
            {#snippet child({ props })}
              <a {...props} href={resolve("/(app)/bills/[id]", { id: billId })}>
                <ReceiptIcon /> Open bill
              </a>
            {/snippet}
          </DropdownMenu.Item>
        {/if}
        <DropdownMenu.Separator />
        <DropdownMenu.Item variant="destructive" onSelect={onDelete}>
          <Trash2Icon /> Delete
        </DropdownMenu.Item>
      </DropdownMenu.Content>
    </DropdownMenu.Root>
  </div>
  {#if cost.status === "to_submit"}
    <form
      method="POST"
      action="?/markSubmitted"
      use:enhance={submitHandler({
        setPending: (v) => (pending = v),
        setErrors: (e) => {
          const message = Object.values(e).flat()[0];
          if (message) toast.error(message);
        },
        successMessage: "Marked as sent",
      })}
    >
      <input type="hidden" name="id" value={cost.id} />
      <Button type="submit" variant="outline" size="sm" disabled={pending}>
        {#if pending}<Spinner />{/if}
        Mark as sent
      </Button>
    </form>
  {:else if ["submitted", "at_insurer", "refund_due"].includes(cost.status)}
    <div>
      <Button
        id="cost-statement-{cost.id}"
        variant="outline"
        size="sm"
        onclick={onStatement}
      >
        {cost.status === "refund_due" ? "Link the refund" : "Enter statement"}
      </Button>
    </div>
  {/if}
</li>
