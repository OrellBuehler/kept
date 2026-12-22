<script lang="ts">
  import Amount from "$lib/components/Amount.svelte";
  import { formatCompactAmount, minor } from "$lib/money";
  import { cn } from "$lib/utils";
  import { usePreferences } from "$lib/preferences.svelte";
  import { layoutSankey, type SankeyGraph, type SankeyNode } from "$lib/sankey";

  const prefs = usePreferences();

  let { graph, currency }: { graph: SankeyGraph; currency: string } = $props();

  const MARGIN = { left: 150, right: 150, top: 8, bottom: 8 };
  const WIDTH = 780;

  const rows = $derived(Math.max(graph.left.length, graph.right.length, 1));
  const height = $derived(Math.max(260, rows * 34));
  const layout = $derived(
    layoutSankey(graph, {
      width: WIDTH - MARGIN.left - MARGIN.right,
      height: height - MARGIN.top - MARGIN.bottom,
      gap: 18,
    }),
  );

  const blurred = $derived(prefs.blur);
  const compact = (value: number) =>
    formatCompactAmount(minor(value), currency, prefs.locale);
  const blurClass = $derived(blurred && "blur-sm select-none hover:blur-none");

  const groups = $derived([
    { title: "Came from", nodes: graph.left },
    { title: "Went to", nodes: graph.right },
  ]);

  function color(n: SankeyNode) {
    if (n.kind === "income") return "var(--color-chart-1)";
    if (n.kind === "saved") return "var(--color-chart-2)";
    if (n.kind === "deficit") return "var(--color-chart-3)";
    if (n.kind === "expense") return n.color ?? "var(--color-chart-5)";
    return "var(--color-muted-foreground)";
  }

  function money(value: number) {
    return prefs.amount(minor(value), currency);
  }

  function short(label: string) {
    return label.length > 18 ? `${label.slice(0, 17)}…` : label;
  }

  const summary = $derived(
    [...graph.left, ...(graph.total ? [graph.total] : []), ...graph.right]
      .map((n) => `${n.label}: ${money(n.value)}`)
      .join("; "),
  );
</script>

<div class="@container">
  <div class="space-y-5 @2xl:hidden">
    {#each groups as group (group.title)}
      <div class="space-y-2">
        <p class="text-muted-foreground text-xs font-medium">{group.title}</p>
        <ul class="space-y-2">
          {#each group.nodes as n (n.id)}
            <li>
              <div class="flex items-center justify-between gap-3 text-sm">
                <span class="min-w-0 break-words">{n.label}</span>
                <Amount value={minor(n.value)} {currency} />
              </div>
              <div
                class="bg-muted mt-1 h-1.5 overflow-hidden rounded-full"
                aria-hidden="true"
              >
                <div
                  class="h-full rounded-full"
                  style:width="{Math.max(
                    2,
                    Math.round(
                      (n.value / (graph.total?.value ?? n.value)) * 100,
                    ),
                  )}%"
                  style:background-color={color(n)}
                ></div>
              </div>
            </li>
          {/each}
        </ul>
      </div>
    {/each}
  </div>

  <div class="hidden @2xl:block">
    <svg
      viewBox="0 0 {WIDTH} {height}"
      class="h-auto w-full"
      role="img"
      aria-label="Where income came from and where it went, in {currency}. {summary}"
    >
      <g transform="translate({MARGIN.left},{MARGIN.top})">
        {#each layout.links as link (link.id)}
          <path
            d={link.path}
            fill="none"
            stroke={color(link.colorNode)}
            stroke-width={Math.max(link.strokeWidth, 1)}
            stroke-opacity="0.3"
          >
            <title>
              {blurred
                ? link.colorNode.label
                : `${link.colorNode.label}: ${money(link.value)}`}
            </title>
          </path>
        {/each}
        {#each layout.nodes as n (n.id)}
          <rect
            x={n.x}
            y={n.y}
            width={n.width}
            height={Math.max(n.height, 1)}
            rx="2"
            fill={color(n)}
          >
            <title>{blurred ? n.label : `${n.label}: ${money(n.value)}`}</title>
          </rect>
          {#if n.column === 1}
            <text
              x={n.x + n.width / 2}
              y={n.y - 4}
              text-anchor="middle"
              class={cn("fill-foreground text-[11px] font-medium", blurClass)}
            >
              {compact(n.value)}
            </text>
          {:else}
            <text
              x={n.column === 0 ? n.x - 6 : n.x + n.width + 6}
              y={n.y + n.height / 2}
              dominant-baseline="middle"
              text-anchor={n.column === 0 ? "end" : "start"}
              class="fill-foreground text-[11px]"
            >
              {short(n.label)}
              <tspan class={cn("fill-muted-foreground", blurClass)}>
                {compact(n.value)}
              </tspan>
            </text>
          {/if}
        {/each}
      </g>
    </svg>
  </div>
</div>
