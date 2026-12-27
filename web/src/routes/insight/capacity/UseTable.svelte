<script lang="ts">
	/** One row for each circuit. The bar is the 95th percentile, the mark the highest mean of 5 minutes, the end of the track the rate. */
	import Load from '#lib/charts/Load.svelte';
	import { load } from '#lib/charts/circuit.ts';
	import { words } from '#lib/format.ts';
	import { linkOf, linkTo } from '#lib/links.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import DataTable, { type Col } from '#lib/table/DataTable.svelte';
	import {
		dateWords,
		growthWords,
		inBusiness,
		kindOf,
		ORDERS,
		overWords,
		shareOf,
		type Dir,
		type Use
	} from './use.ts';

	interface Props {
		rows: readonly Use[];
		order: string;
		chosen: readonly string[];
	}
	let { rows, order = $bindable(), chosen }: Props = $props();
	const wide = (s: number): string => `${Math.min(100, s * 100)}%`;
	const idOf = (u: Use): string => String(u.circuit.id);
	/** A click on the only chosen one takes the choice back. */
	const pick = (u: Use) => (e: MouseEvent) =>
		focus.toggle('circuit', idOf(u), u.circuit.name, e.ctrlKey || e.metaKey);
	const rateOf = (u: Use): string =>
		u.in.rate <= 0 && u.out.rate <= 0
			? 'rate not known'
			: u.in.rate === u.out.rate
				? words(u.in.rate)
				: `${words(u.in.rate)} in, ${words(u.out.rate)} out`;
	const cols: Col<Use>[] = [
		{ id: 'name', name: 'Circuit', cell: name, ...sortBy('name') },
		{
			id: 'site',
			name: 'Site',
			text: (u) => u.site.name,
			href: (u) => linkTo(u.site),
			...sortBy('site'),
			minor: true
		},
		{ id: 'in', name: '↑ In', cell: up, ...sortBy('in') },
		{ id: 'out', name: '↓ Out', cell: down, ...sortBy('out') },
		{
			id: 'business',
			name: 'Business hours',
			cell: business,
			...sortBy('business'),
			right: true,
			minor: true
		},
		{ id: 'over', name: 'Over 80%', text: overWords, ...sortBy('over'), right: true, minor: true },
		{
			id: 'grows',
			name: 'In 30 days',
			text: growthWords,
			...sortBy('grows'),
			right: true,
			minor: true
		},
		{ id: 'full', name: 'Full', cell: full, ...sortBy('full'), right: true }
	];
	function sortBy(id: string): Pick<Col<Use>, 'sort'> {
		const sort = ORDERS[id];
		return sort ? { sort } : {};
	}
</script>

{#snippet name(u: Use)}
	<div class="who">
		<button class="name" aria-pressed={chosen.includes(idOf(u))} onclick={pick(u)}>
			{u.circuit.name}
		</button>
		<small>
			{#if u.circuit.interface && u.circuit.interface_id}
				<a href={linkOf('interface', String(u.circuit.interface_id))}>
					{u.circuit.router?.name}
					{u.circuit.interface.name}
				</a>,{/if}
			{kindOf(u)}, {rateOf(u)}{u.from_counters || u.coverage.status === 'none'
				? ''
				: ', from flows'}
		</small>
	</div>
{/snippet}

{#snippet way(u: Use, dir: Dir)}
	{const p95 = $derived(shareOf(u[dir].p95, u[dir]))}
	{const peak = $derived(shareOf(u[dir].peak, u[dir]))}
	<div class="way">
		<span class="track" aria-hidden="true">
			{#if p95 !== null}<i class={{ stripe: dir === 'out' }} style:width={wide(p95)}></i>{/if}
			{#if peak !== null}<em class={load(peak)} style:left={wide(peak)}></em>{/if}
		</span>
		<b>
			{#if p95 !== null}<Load share={p95} />{:else if u[dir].p95 !== null}{words(
					u[dir].p95
				)}{:else}<span class="none">no data</span>{/if}
		</b>
		{#if peak !== null}<span class="sr-only">, highest <Load share={peak} /></span>{/if}
	</div>
{/snippet}
{#snippet up(u: Use)}{@render way(u, 'in')}{/snippet}
{#snippet down(u: Use)}{@render way(u, 'out')}{/snippet}

{#snippet business(u: Use)}
	{const w = $derived(inBusiness(u))}
	{#if w}<Load share={w.share} /> {w.dir}{:else}<span class="none">not known</span>{/if}
{/snippet}
{#snippet full(u: Use)}
	{#if u.full_on}{dateWords(u.full_on)}{:else}<span class="none">
			{u.grows === null ? 'too few days' : 'no date'}
		</span>{/if}
{/snippet}

<DataTable
	caption="Circuits against their rate"
	{cols}
	{rows}
	key={idOf}
	bind:order
	onorder={() => undefined}
	chosen={(u) => chosen.includes(idOf(u))}
/>

<style>
	.who {
		min-width: 130px;
	}
	.name {
		padding: 0;
		border: 0;
		background: none;
		color: var(--ink-link);
		font: inherit;
		font-weight: 600;
		text-align: left;
		cursor: pointer;
		min-height: max(24px, var(--touch));
	}
	.name:hover {
		text-decoration: underline;
	}
	small {
		display: block;
		color: var(--ink-muted);
		font-size: 12px;
		line-height: 16px;
	}
	small a {
		color: inherit;
	}
	.way {
		display: grid;
		grid-template-columns: minmax(48px, 1fr) 56px;
		gap: 10px;
		align-items: center;
		min-width: 130px;
		line-height: 20px;
	}
	b {
		font-weight: 600;
		font-variant-numeric: tabular-nums;
		text-align: right;
		white-space: nowrap;
	}
	.none {
		color: var(--ink-muted);
		font-weight: 400;
	}
	.track {
		position: relative;
		height: 9px;
		border-radius: 2px;
		background: color-mix(in srgb, var(--ink) 8%, transparent);
	}
	i {
		--c: var(--flow-in);
		display: block;
		height: 100%;
		border-radius: 0 2px 2px 0;
		background: var(--c);
	}
	em {
		position: absolute;
		top: -3px;
		bottom: -3px;
		width: 2px;
		background: var(--ink);
	}
	em.full {
		width: 3px;
		background: var(--status-critical);
	}
	@media (max-width: 760px) {
		.way {
			grid-template-columns: minmax(0, 1fr);
			gap: 4px;
			min-width: 62px;
		}
		.who {
			min-width: 0;
		}
	}
</style>
