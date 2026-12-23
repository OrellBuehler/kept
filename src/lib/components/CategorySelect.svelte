<script lang="ts">
  import { enhance } from "$app/forms";
  import { toast } from "svelte-sonner";
  import WandIcon from "@lucide/svelte/icons/wand-sparkles";
  import { Button } from "$lib/components/ui/button";
  import * as NativeSelect from "$lib/components/ui/native-select";
  import { Spinner } from "$lib/components/ui/spinner";
  import { categoryLabel, type CategoryOption } from "$lib/category-types";
  import { failureMessage } from "$lib/form-submit";
  import { cn } from "$lib/utils";

  let {
    transactionId,
    categoryId,
    categories,
    class: className,
  }: {
    transactionId: string;
    categoryId: string | null;
    categories: CategoryOption[];
    class?: string;
  } = $props();

  let form = $state<HTMLFormElement>();
  let pending = $state(false);
  // Follows the saved value; the select writes the unsaved choice here until the save settles.
  let selected = $derived(categoryId ?? "");

  // Offered once, right after a choice: a rule for this payee.
  let offer = $state<{ categoryId: string; payee: string } | null>(null);
  let alsoFiled = $state<number | null>(null);
  let adding = $state(false);
  const offered = $derived(categories.find((c) => c.id === offer?.categoryId));
</script>

<div class={cn("grid w-full gap-2", className)}>
  <form
    bind:this={form}
    method="POST"
    action="?/setCategory"
    class="w-full"
    use:enhance={() => {
      pending = true;
      offer = null;
      alsoFiled = null;
      return async ({ result, update }) => {
        pending = false;
        if (result.type === "success") {
          offer = (result.data?.offer ?? null) as typeof offer;
          await update({ reset: false, navigate: false });
          toast.success("Category saved");
        } else {
          // Put the saved category back; the select would otherwise keep showing the failed choice.
          selected = categoryId ?? "";
          toast.error(
            failureMessage(
              result,
              "Could not change the category. Please try again.",
            ),
          );
          await update({ reset: false, refreshAll: true, navigate: false });
        }
      };
    }}
  >
    <input type="hidden" name="transactionId" value={transactionId} />
    <NativeSelect.Root
      name="categoryId"
      aria-label="Category"
      class="h-8 w-full text-xs"
      bind:value={selected}
      disabled={pending}
      onclick={(e) => e.stopPropagation()}
      onchange={() => form?.requestSubmit()}
    >
      <NativeSelect.Option value="">Uncategorized</NativeSelect.Option>
      {#each categories as c (c.id)}
        <NativeSelect.Option value={c.id}>
          {categoryLabel(c, categories)}
        </NativeSelect.Option>
      {/each}
    </NativeSelect.Root>
  </form>

  <div aria-live="polite">
    {#if offer && offered}
      <form
        method="POST"
        action="?/alwaysCategorize"
        use:enhance={() => {
          adding = true;
          return async ({ result, update }) => {
            adding = false;
            offer = null;
            if (result.type === "success") {
              alsoFiled = Number(result.data?.categorized ?? 0);
            } else {
              toast.error(failureMessage(result));
            }
            await update({ reset: false, navigate: false });
          };
        }}
      >
        <input type="hidden" name="transactionId" value={transactionId} />
        <input type="hidden" name="categoryId" value={offer.categoryId} />
        <Button
          type="submit"
          variant="outline"
          size="sm"
          class="h-auto min-h-9 w-full justify-start py-1.5 text-start whitespace-normal"
          disabled={adding}
        >
          {#if adding}<Spinner />{:else}<WandIcon />{/if}
          <span class="min-w-0 wrap-anywhere">
            Always use {categoryLabel(offered, categories)} for {offer.payee}
          </span>
        </Button>
      </form>
    {:else if alsoFiled !== null}
      <p class="text-muted-foreground text-xs">
        Rule added.
        {#if alsoFiled > 0}
          {alsoFiled} more {alsoFiled === 1 ? "payment" : "payments"} categorized.
        {/if}
      </p>
    {/if}
  </div>
</div>
