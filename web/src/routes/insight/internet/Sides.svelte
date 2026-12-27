<script lang="ts">
	/**
	 * The same traffic on both sides of the firewall, one chart under the other. The two never add up. Where the selection means
	 * nothing on one side, that side says why, and shows nothing else in its place.
	 */
	import { api, type Schema } from '#lib/api/client.ts';
	import { useGet } from '#lib/ask/ask.ts';
	import FlowChart from '#lib/charts/FlowChart.svelte';
	import { seriesOf } from '#lib/charts/series.ts';
	import { phone } from '#lib/explore/screen.ts';
	import { inAndOut, words } from '#lib/format.ts';
	import Panel from '#lib/frame/Panel.svelte';
	import { gapWords, missing } from '#lib/frame/states.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import DataTable, { type Col } from '#lib/table/DataTable.svelte';
	import { sideRows, type SideRow } from './internet.ts';

	const body = $derived(focus.ask());
	const sides = useGet(
		() => ['internet', 'sides', body],
		(signal) => api.POST('/internet/both-sides', { body, signal })
	);
	const mode = $derived(focus.view.direction);
	/** One place under both charts, so that the eye compares one moment. */
	let at = $state<number | null>(null);
	const cell = (r: SideRow, side: 'inside' | 'outside', dir: 'in' | 'out'): string =>
		r[side] ? words(r[side][dir]) : 'in the others';
	const col = (side: 'inside' | 'outside', dir: 'in' | 'out'): Col<SideRow> => ({
		id: `${side}-${dir}`,
		name: `${dir === 'in' ? 'In' : 'Out'}, ${side}`,
		text: (r) => cell(r, side, dir),
		sort: (r) => r[side]?.[dir],
		right: true
	});
	/** A side that cannot answer has no columns: its traffic is in no other row either. */
	const seen = $derived(
		(['inside', 'outside'] as const).filter((s) => !sides.data || sides.data[s])
	);
	const cols = $derived([
		{ id: 'name', name: 'Provider', text: (r: SideRow) => r.name, sort: (r: SideRow) => r.name },
		...(['in', 'out'] as const)
			.filter((d) => mode !== (d === 'in' ? 'out' : 'in'))
			.flatMap((d) => seen.map((s) => col(s, d)))
	]);
</script>

{#snippet side(name: string, a: Schema['Answer'] | undefined, why: string | undefined)}
	<div class="side">
		<h3>
			{name}
			{#if a}<small>{inAndOut(a.total, a.measure)}</small>{/if}
		</h3>
		{#if a}
			{const series = $derived({ ...seriesOf(a), bands: [seriesOf(a).total] })}
			<FlowChart
				{series}
				{mode}
				bind:at
				label="Internet traffic {name.toLowerCase()}"
				height={phone.current ? 190 : 210}
				gap={gapWords(a.info)}
				onrange={(from, to) => focus.zoom({ from, to })}
			/>
			{#if missing(a.info).length > 0}<p>{missing(a.info).slice(0, 2).join(' ')}</p>{/if}
		{:else}
			<div class="why">
				<p>{why}</p>
				<button class="control" onclick={() => focus.clear()}>Show everything</button>
			</div>
		{/if}
	</div>
{/snippet}

<Panel
	title="Both sides of the firewall"
	note="The same traffic, seen twice. Never add it up"
	ask={sides}
	height={440}
	table={(s) => ({
		columns: [
			{ name: 'Provider' },
			...['In, inside', 'In, outside', 'Out, inside', 'Out, outside'].map((name) => ({
				name,
				measure: 'bits_per_second' as const
			}))
		],
		rows: sideRows(s).map((r) => ({
			cells: [r.name, r.inside?.in, r.outside?.in, r.inside?.out, r.outside?.out].map(
				(v) => v ?? null
			)
		}))
	})}
>
	{#snippet children(s)}
		<div class="both">
			<div>
				{@render side('Inside', s.inside, s.no_inside)}
				{@render side('Outside', s.outside, s.no_outside)}
			</div>
			<div>
				{#if s.inside || s.outside}
					<DataTable
						caption="Each provider on both sides of the firewall"
						{cols}
						rows={sideRows(s)}
						key={(r) => r.id}
						height={420}
					/>
				{/if}
				<p>
					Outside, flo also sees what the firewall stops and the tunnels between sites. Traffic of a
					site with its own Internet line shows only in the inside view.
				</p>
			</div>
		</div>
	{/snippet}
</Panel>

<style>
	.both {
		display: grid;
		grid-template-columns: minmax(0, 7fr) minmax(0, 5fr);
		gap: 16px 28px;
	}
	.side + .side {
		margin-top: 14px;
	}
	h3 {
		display: flex;
		align-items: baseline;
		gap: 10px;
		margin: 0 0 2px;
		font: 600 13.5px/20px var(--font-body);
	}
	small,
	p {
		color: var(--ink-secondary);
		font-size: 12.5px;
		font-weight: 400;
		font-variant-numeric: tabular-nums;
	}
	p {
		margin: 8px 0 0;
	}
	.why {
		display: grid;
		align-content: center;
		justify-items: center;
		gap: 12px;
		min-height: 190px;
		border-radius: 4px;
		background: var(--surface-alt);
		text-align: center;
	}
	.why p {
		max-width: 52ch;
		margin: 0;
	}
	@media (max-width: 1080px) {
		.both {
			grid-template-columns: minmax(0, 1fr);
		}
	}
</style>
