<script lang="ts">
  import { Button } from "$lib/components/ui/button";

  let {
    page,
    pageSize,
    pageCount,
    total,
    href,
  }: {
    page: number;
    pageSize: number;
    pageCount: number;
    total: number;
    href: (page: number) => string;
  } = $props();

  const first = $derived((page - 1) * pageSize + 1);
  const last = $derived(Math.min(total, page * pageSize));
</script>

{#if pageCount > 1}
  <nav
    class="flex flex-wrap items-center justify-between gap-2"
    aria-label="Pagination"
  >
    <p class="text-muted-foreground text-sm tabular-nums">
      {first}–{last} of {total}
    </p>
    <div class="flex items-center gap-2">
      <Button
        variant="outline"
        href={href(page - 1)}
        disabled={page <= 1}
        aria-disabled={page <= 1}
      >
        Previous
      </Button>
      <Button
        variant="outline"
        href={href(page + 1)}
        disabled={page >= pageCount}
        aria-disabled={page >= pageCount}
      >
        Next
      </Button>
    </div>
  </nav>
{/if}
