<script lang="ts">
	/** Every site on one page. The headline says what is wrong, and the cell with the color says where. */
	import { api } from '../api/client.ts';
	import { chart, useAnswer, useGet } from '../ask/ask.ts';
	import SmallLine from '../charts/SmallLine.svelte';
	import { bothEnds } from '../explore/fields.ts';
	import Said from '../frame/Said.svelte';
	import { troubleOf } from '../frame/states.ts';
	import Waiting from '../frame/Waiting.svelte';
	import { focus } from '../state/focus.svelte.ts';
	import { useWallSites } from './data.ts';
	import type { Size } from './layout.ts';
	import { BETWEEN, cellsOf, headlineOf, KEYS, sheetOf } from './sites.ts';

	let { room, turn }: { room: Size; turn: number } = $props();
	/** The headline with the key beside it, and the line below the cells. */
	const HEAD = 62;
	const LINE = 18;
	const sites = useWallSites();
	const traffic = useAnswer(() =>
		chart({
			kind: 'ranking',
			group_by: ['near.site'],
			...bothEnds(['near.site']),
			limit: 500,
			trend: true
		})
	);
	/** The same question as that of the panel with the circuits. */
	const circuits = useGet(
		() => ['circuit-use', focus.ask()],
		(signal) => api.POST('/capacity/circuits', { body: focus.ask(), signal })
	);
	/** An old answer stays after a failure, and it does not say what is so now. */
	const uses = $derived(circuits.error ? undefined : circuits.data?.items);
	const seen = $derived(traffic.error ? undefined : traffic.data);
	const cells = $derived(cellsOf(sites.data?.sites ?? [], seen, uses, focus.empty));
	/** While a part is not here, nobody knows whether all is well. */
	const headline = $derived(
		circuits.error
			? 'The circuits are not known'
			: sites.data && seen && uses
				? headlineOf(cells)
				: 'Every site'
	);
	const wide = $derived(room.w >= 700);
	const head = $derived(wide ? HEAD : HEAD * 1.8);
	/** So many lines the words below the cells take. */
	const foot = $derived(4 + LINE * (room.w >= 1300 ? 1 : wide ? 2 : 4));
	const grid = $derived({ w: room.w, h: room.h - head - foot });
	const sheet = $derived(sheetOf(cells, grid, turn));
	const cell = $derived((grid.w - BETWEEN * (sheet.columns - 1)) / sheet.columns);
	const high = $derived((grid.h - BETWEEN * (sheet.rows - 1)) / sheet.rows);
	const failed = $derived(sites.error ?? traffic.error);
	/** Without the circuits nobody knows either which of them were measured. */
	const keys = $derived(
		KEYS.map((k) => ({ ...k, n: cells.filter((c) => c.state === k.state).length })).filter(
			(k) => k.n > 0 && (uses || k.state !== 'unknown')
		)
	);
</script>

<div class="every" style:--head="{head}px" style:--foot="{foot}px">
	<div class={['head', { wide }]}>
		<h2>{headline}</h2>
		<ul>
			{#each keys as k (k.state)}
				<li class={k.state}><b>{k.sign} {k.n}</b>{k.says}</li>
			{/each}
		</ul>
	</div>
	{#if failed && cells.length === 0}
		<Said trouble={troubleOf(failed)} height={grid.h} />
	{:else if !sites.data}<Waiting height={grid.h} />
	{:else if cells.length === 0}
		<Said nothing="No site yet. An admin adds them under Admin, Places." height={grid.h} />
	{:else}
		<ol
			style:grid-template-columns="repeat({sheet.columns}, minmax(0, 1fr))"
			style:grid-auto-rows="{high}px"
			style:gap="{BETWEEN}px"
		>
			{#each sheet.cells as c (c.id)}
				<li class={c.state}>
					<b title={c.name}>{c.code}</b>
					<span class="says">
						{#if c.state === 'full'}<i aria-hidden="true">▲</i>{:else if c.state === 'nearly'}<i
								aria-hidden="true"
							>
								●
							</i>{/if}{c.says}
					</span>
					<span class="line">
						<SmallLine values={c.trend} width={cell} height={Math.max(14, high - 24)} />
					</span>
				</li>
			{/each}
		</ol>
	{/if}
	<p>
		{#if circuits.error}<span class="bad">
				▲ The circuits are not known. {troubleOf(circuits.error).title}
			</span>
		{:else if uses}<span>
				The busiest circuit of each site: 95th percentile against its rate{uses.some(
					(u) => !u.from_counters
				)
					? '. Where it comes from flows, the line carries more'
					: ''}.
			</span>{/if}
		{#if seen?.both_ends}<span>The line below a site is all of its own traffic.</span>{/if}
		{#if traffic.error && cells.length > 0}<span class="bad">▲ The traffic is not known.</span>{/if}
		{#if sheet.pages > 1}<span>
				Page {(turn % sheet.pages) + 1} of {sheet.pages} of all sites, worst first
			</span>{/if}
	</p>
</div>

<style>
	.every {
		display: grid;
		grid-template-rows: var(--head) minmax(0, 1fr) var(--foot);
		height: 100%;
	}
	.head {
		display: grid;
		align-content: start;
		gap: 6px;
	}
	.head.wide {
		display: flex;
		align-items: start;
		justify-content: space-between;
		gap: 24px;
	}
	h2 {
		margin: 0;
		font: 700 44px/54px var(--font-body);
		letter-spacing: -0.03em;
		text-wrap: balance;
	}
	.head:not(.wide) h2 {
		font-size: 34px;
		line-height: 40px;
	}
	ul,
	ol {
		margin: 0;
		padding: 0;
		list-style: none;
	}
	ul {
		display: flex;
		gap: 26px;
		color: var(--ink-secondary);
		font-size: 13px;
		white-space: nowrap;
	}
	ul b {
		display: block;
		color: var(--ink);
		font-size: 26px;
		font-variant-numeric: tabular-nums;
		line-height: 32px;
	}
	ul .full b {
		color: var(--ink-error);
	}
	ul .nearly b {
		color: var(--ink-warning);
	}
	ol {
		display: grid;
		align-content: start;
	}
	ol li {
		--c: var(--flow-in);
		position: relative;
		display: grid;
		grid-template: auto minmax(0, 1fr) / auto minmax(0, 1fr);
		gap: 0 8px;
		padding: 3px 7px 0;
		overflow: hidden;
		border-radius: 4px;
		background: color-mix(in srgb, var(--ink) 5%, var(--surface));
		font-size: 15.5px;
		font-variant-numeric: tabular-nums;
		line-height: 20px;
	}
	ol b {
		font-weight: 700;
	}
	.says {
		overflow: hidden;
		text-align: right;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	i {
		margin-right: 0.35em;
		color: var(--mark);
		font-size: 0.68em;
		font-style: normal;
		vertical-align: 0.12em;
	}
	.line {
		position: absolute;
		right: 0;
		bottom: 0;
		left: 0;
	}
	.line :global(svg) {
		stroke: var(--c);
	}
	.line :global(.under) {
		fill: color-mix(in srgb, var(--c) 26%, transparent);
	}
	ol .full {
		--c: var(--status-critical);
		--mark: var(--ink-error);
		background: color-mix(in srgb, var(--status-critical) 20%, var(--surface));
	}
	ol .nearly {
		--c: var(--edge-attention);
		--mark: var(--ink-warning);
		background: color-mix(in srgb, var(--status-warning) 16%, var(--surface));
	}
	ol :is(.unknown, .gaps) .says {
		color: var(--ink-muted);
		font-size: 13px;
	}
	ol :is(.full, .silent) .says {
		font-weight: 700;
	}
	/* Missing data leans left, as in every chart. The words stand on the plain surface. */
	ol .silent {
		--c: var(--ink-muted);
		--hatch: color-mix(in srgb, var(--ink) 18%, var(--surface));
		background: linear-gradient(
				45deg,
				var(--hatch) 0 12.5%,
				var(--surface) 12.5% 50%,
				var(--hatch) 50% 62.5%,
				var(--surface) 62.5%
			)
			0 0 / 8px 8px;
	}
	ol .silent :is(b, .says) {
		justify-self: start;
		padding: 0 4px;
		margin: 0 -4px;
		border-radius: 3px;
		background: var(--surface);
	}
	ol .silent .says {
		justify-self: end;
	}
	p {
		display: flex;
		flex-wrap: wrap;
		gap: 0 20px;
		align-self: end;
		margin: 0;
		overflow: hidden;
		color: var(--ink-secondary);
		font-size: 12.5px;
		line-height: 18px;
		max-height: calc(var(--foot) - 4px);
	}
	.bad {
		color: var(--ink-warning);
	}
</style>
