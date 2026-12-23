<script lang="ts">
  import { enhance } from "$app/forms";
  import { toast } from "svelte-sonner";
  import * as Card from "$lib/components/ui/card";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu";
  import * as Empty from "$lib/components/ui/empty";
  import * as Tabs from "$lib/components/ui/tabs";
  import { Button } from "$lib/components/ui/button";
  import { Input } from "$lib/components/ui/input";
  import { Spinner } from "$lib/components/ui/spinner";
  import PageHeader from "$lib/components/app/page-header.svelte";
  import CategoryBadge from "$lib/components/CategoryBadge.svelte";
  import ConfirmActionDialog from "$lib/components/ConfirmActionDialog.svelte";
  import { categoryLabel, type CategoryKind } from "$lib/category-types";
  import { failureMessage } from "$lib/form-submit";
  import { usePreferences } from "$lib/preferences.svelte";
  import { cn } from "$lib/utils";
  import MoreHorizontalIcon from "@lucide/svelte/icons/ellipsis";
  import PencilIcon from "@lucide/svelte/icons/pencil";
  import PlayIcon from "@lucide/svelte/icons/play";
  import PlusIcon from "@lucide/svelte/icons/plus";
  import TagsIcon from "@lucide/svelte/icons/tags";
  import Trash2Icon from "@lucide/svelte/icons/trash-2";
  import type { PageData, PageProps } from "./$types";
  import CategoryFormDialog from "./CategoryFormDialog.svelte";
  import RuleFormDialog from "./RuleFormDialog.svelte";

  type Category = PageData["categories"][number];
  type Rule = PageData["rules"][number];

  let { data }: PageProps = $props();

  const prefs = usePreferences();

  let tab = $state("categories");
  let search = $state("");
  // Once used, the box stays: the filter still applies when rules get fewer.
  let searched = $state(false);
  let categoryOpen = $state(false);
  let editingCategory = $state<Category | null>(null);
  let deleteCategoryOpen = $state(false);
  let deletingCategory = $state<Category | null>(null);
  let ruleOpen = $state(false);
  let editingRule = $state<Rule | null>(null);
  let deleteRuleOpen = $state(false);
  let deletingRule = $state<Rule | null>(null);
  let applying = $state(false);
  let addingCommon = $state(false);

  const topLevel = $derived(data.categories.filter((c) => c.parentId === null));

  const KIND_LABELS: Record<CategoryKind, string> = {
    expense: "Spending",
    income: "Income",
  };
  const sections = $derived(
    (["expense", "income"] as const)
      .map((kind) => ({
        kind,
        items: data.categories.filter((c) => c.kind === kind),
      }))
      .filter((s) => s.items.length > 0),
  );

  function conditions(rule: Rule) {
    const out: string[] = [];
    if (rule.counterpartyContains)
      out.push(`name contains "${rule.counterpartyContains}"`);
    if (rule.descriptionContains)
      out.push(`description contains "${rule.descriptionContains}"`);
    if (rule.counterpartyIban)
      out.push(`IBAN is ${prefs.iban(rule.counterpartyIban) ?? "(hidden)"}`);
    if (rule.amountSign === "income") out.push("money comes in");
    if (rule.amountSign === "expense") out.push("money goes out");
    const text = out.join(" and ");
    return text.charAt(0).toUpperCase() + text.slice(1);
  }

  const rules = $derived(
    data.rules.map((rule) => {
      const category = data.categories.find((c) => c.id === rule.categoryId);
      return {
        rule,
        category,
        text: conditions(rule),
        label: category
          ? categoryLabel(category, data.categories)
          : rule.categoryName,
      };
    }),
  );
  const visibleRules = $derived.by(() => {
    const q = search.trim().toLowerCase();
    if (!q) return rules;
    return rules.filter((r) =>
      `${r.text} ${r.label}`.toLowerCase().includes(q),
    );
  });

  function openCategory(category: Category | null) {
    editingCategory = category;
    categoryOpen = true;
  }
  function openRule(rule: Rule | null) {
    editingRule = rule;
    ruleOpen = true;
  }
</script>

<svelte:head>
  <title>Categories · Kept</title>
</svelte:head>

<PageHeader
  title="Categories"
  description="Sort payments into groups to see where the money goes."
  class="mb-6"
>
  {#snippet actions()}
    {#if tab === "categories"}
      <Button onclick={() => openCategory(null)}>
        <PlusIcon /> Add category
      </Button>
    {:else}
      <Button
        onclick={() => openRule(null)}
        disabled={data.categories.length === 0}
      >
        <PlusIcon /> Add rule
      </Button>
    {/if}
  {/snippet}
</PageHeader>

<Tabs.Root bind:value={tab} class="gap-4">
  <Tabs.List class="w-full sm:w-fit">
    <Tabs.Trigger value="categories" class="sm:px-4">Categories</Tabs.Trigger>
    <Tabs.Trigger value="rules" class="sm:px-4">Automatic rules</Tabs.Trigger>
  </Tabs.List>

  <Tabs.Content value="categories">
    {#if data.categories.length === 0}
      <Empty.Root class="border border-dashed">
        <Empty.Header>
          <Empty.Media variant="icon"><TagsIcon /></Empty.Media>
          <Empty.Title>No categories yet</Empty.Title>
          <Empty.Description>
            Create your own, for example "Groceries" or "Salary", or start with
            a common set you can change.
          </Empty.Description>
        </Empty.Header>
        <Empty.Content>
          <form
            method="POST"
            action="?/addCommonCategories"
            use:enhance={() => {
              addingCommon = true;
              return async ({ result, update }) => {
                addingCommon = false;
                if (result.type !== "success") {
                  toast.error(failureMessage(result));
                }
                await update({ reset: false, navigate: false });
              };
            }}
          >
            <Button type="submit" variant="outline" disabled={addingCommon}>
              {#if addingCommon}<Spinner />{/if}
              Add common categories
            </Button>
          </form>
        </Empty.Content>
      </Empty.Root>
    {:else}
      <Card.Root>
        <Card.Content class="grid gap-5">
          {#each sections as section (section.kind)}
            <section aria-labelledby="kind-{section.kind}">
              <h2
                id="kind-{section.kind}"
                class="text-muted-foreground text-xs font-medium"
              >
                {KIND_LABELS[section.kind]}
              </h2>
              <ul class="divide-y">
                {#each section.items as category (category.id)}
                  <li
                    class={cn(
                      "flex min-h-11 items-center gap-3",
                      category.parentId !== null && "ps-7",
                    )}
                  >
                    <CategoryBadge
                      name={category.name}
                      color={category.color}
                      icon={category.icon}
                      class="flex-1 text-sm font-medium"
                    />
                    {#if category.transactionCount > 0}
                      <span
                        class="text-muted-foreground shrink-0 text-xs tabular-nums"
                      >
                        {category.transactionCount}
                        {category.transactionCount === 1
                          ? "payment"
                          : "payments"}
                      </span>
                    {/if}
                    <DropdownMenu.Root>
                      <DropdownMenu.Trigger>
                        {#snippet child({ props })}
                          <Button
                            {...props}
                            variant="ghost"
                            size="icon"
                            aria-label="Actions for {category.name}"
                          >
                            <MoreHorizontalIcon />
                          </Button>
                        {/snippet}
                      </DropdownMenu.Trigger>
                      <DropdownMenu.Content align="end">
                        <DropdownMenu.Item
                          onSelect={() => openCategory(category)}
                        >
                          <PencilIcon /> Edit
                        </DropdownMenu.Item>
                        <DropdownMenu.Item
                          variant="destructive"
                          onSelect={() => {
                            deletingCategory = category;
                            deleteCategoryOpen = true;
                          }}
                        >
                          <Trash2Icon /> Delete
                        </DropdownMenu.Item>
                      </DropdownMenu.Content>
                    </DropdownMenu.Root>
                  </li>
                {/each}
              </ul>
            </section>
          {/each}
        </Card.Content>
      </Card.Root>
    {/if}
  </Tabs.Content>

  <Tabs.Content value="rules">
    <Card.Root>
      <Card.Header>
        <Card.Description>
          New payments get a category automatically. The first matching rule
          wins, and a category you set yourself stays.
        </Card.Description>
      </Card.Header>
      <Card.Content class="grid gap-3">
        {#if data.rules.length === 0}
          <p
            class="text-muted-foreground rounded-md border border-dashed p-4 text-sm"
          >
            {data.categories.length === 0
              ? "Add a category first, then create rules for it."
              : "No rules yet."}
          </p>
        {:else}
          <form
            method="POST"
            action="?/applyRules"
            use:enhance={() => {
              applying = true;
              return async ({ result, update }) => {
                applying = false;
                if (result.type === "success") {
                  const { categorized, scanned } = result.data as {
                    categorized: number;
                    scanned: number;
                  };
                  toast.success(
                    `Categorized ${categorized} of ${scanned} uncategorized ${scanned === 1 ? "payment" : "payments"}.`,
                  );
                  await update({ reset: false, navigate: false });
                } else {
                  toast.error("Something went wrong. Please try again.");
                }
              };
            }}
          >
            <Button type="submit" variant="outline" disabled={applying}>
              {#if applying}<Spinner />{:else}<PlayIcon />{/if}
              Apply to uncategorized payments
            </Button>
          </form>
          {#if data.rules.length > 8 || searched}
            <Input
              type="search"
              bind:value={search}
              oninput={() => (searched = true)}
              placeholder="Find a rule"
              aria-label="Find a rule"
            />
          {/if}
          {#if visibleRules.length === 0}
            <p class="text-muted-foreground py-2 text-sm">No rule matches.</p>
          {:else}
            <ul class="divide-y">
              {#each visibleRules as { rule, category, text, label } (rule.id)}
                <li class="flex items-center gap-3 py-2">
                  <div class="min-w-0 flex-1">
                    <p class="text-sm break-words">{text}</p>
                    <p
                      class="text-muted-foreground mt-0.5 flex flex-wrap items-center gap-x-2 text-xs"
                    >
                      <CategoryBadge
                        name={label}
                        color={category?.color}
                        icon={category?.icon}
                      />
                      {#if rule.priority !== 100}
                        <span>priority {rule.priority}</span>
                      {/if}
                    </p>
                  </div>
                  <DropdownMenu.Root>
                    <DropdownMenu.Trigger>
                      {#snippet child({ props })}
                        <Button
                          {...props}
                          variant="ghost"
                          size="icon"
                          aria-label="Actions for rule: {text}"
                        >
                          <MoreHorizontalIcon />
                        </Button>
                      {/snippet}
                    </DropdownMenu.Trigger>
                    <DropdownMenu.Content align="end">
                      <DropdownMenu.Item onSelect={() => openRule(rule)}>
                        <PencilIcon /> Edit
                      </DropdownMenu.Item>
                      <DropdownMenu.Item
                        variant="destructive"
                        onSelect={() => {
                          deletingRule = rule;
                          deleteRuleOpen = true;
                        }}
                      >
                        <Trash2Icon /> Delete
                      </DropdownMenu.Item>
                    </DropdownMenu.Content>
                  </DropdownMenu.Root>
                </li>
              {/each}
            </ul>
          {/if}
        {/if}
      </Card.Content>
    </Card.Root>
  </Tabs.Content>
</Tabs.Root>

<CategoryFormDialog
  bind:open={categoryOpen}
  category={editingCategory}
  {topLevel}
/>

<RuleFormDialog
  bind:open={ruleOpen}
  rule={editingRule}
  categories={data.categories}
/>

<ConfirmActionDialog
  bind:open={deleteCategoryOpen}
  title="Delete {deletingCategory?.name ?? 'category'}?"
  description="Its payments become uncategorized and its rules and budgets are deleted. Subcategories stay as top-level categories."
  action="?/deleteCategory"
  fields={{ id: deletingCategory?.id ?? "" }}
  successMessage="Category deleted"
/>

<ConfirmActionDialog
  bind:open={deleteRuleOpen}
  title="Delete this rule?"
  description="Payments it already categorized keep their category."
  action="?/deleteRule"
  fields={{ id: deletingRule?.id ?? "" }}
  successMessage="Rule deleted"
/>
