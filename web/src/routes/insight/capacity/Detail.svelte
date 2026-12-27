<script lang="ts">
	/** The chosen circuit: over time against its rate, when it will be full, what uses it, and the other circuits of its site. */
	import { api } from '#lib/api/client.ts';
	import { useGet } from '#lib/ask/ask.ts';
	import Circuit from '#lib/charts/Circuit.svelte';
	import { detailOf, fullOf } from '#lib/dashboards/circuits.ts';
	import RankPanel from '#lib/explore/RankPanel.svelte';
	import RateChart from '#lib/explore/RateChart.svelte';
	import { phone } from '#lib/explore/screen.ts';
	import Panel from '#lib/frame/Panel.svelte';
	import Said from '#lib/frame/Said.svelte';
	import { gapWords } from '#lib/frame/states.ts';
	import { pageAt } from '#lib/entity/open.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { ofSeries } from '#lib/table/numbers.ts';
	import TrendChart from './TrendChart.svelte';
	import { DIRS, ofDays, seriesFrom, type Dir, type Forecast, type Use } from './use.ts';

	let { id }: { id: string } = $props();
	const body = $derived({ time: focus.time });
	const forecast = useGet(
		() => ['capacity', 'circuit', id, body],
		(signal) =>
			api.POST('/capacity/circuits/{id}', { params: { path: { id: Number(id) } }, body, signal })
	);
	let at = $state<number | null>(null);
	/** The way that fills first, until someone chooses the other one. */
	let way = $state<Dir | null>(null);
	const shown = $derived(way ?? forecast.data?.use.fills ?? 'in');
	const name = $derived(forecast.data?.use.circuit.name ?? 'The circuit');
	const link = (u: Use): { href: string } | Record<string, never> => {
		const href = u.circuit.interface_id
			? pageAt('interface', String(u.circuit.interface_id))
			: undefined;
		return href ? { href } : {};
	};
	const nobody = (f: Forecast): boolean => f.use.coverage.status === 'none';
</script>

<Panel
	title="{name} over time"
	note={forecast.data
		? forecast.data.use.from_counters
			? 'By the counters of its interface'
			: 'By its flows: the line carries a little more'
		: undefined}
	span={8}
	ask={forecast}
	height={phone.current ? 340 : 420}
	table={(f) => ofSeries(seriesFrom(f))}
>
	{#snippet children(f)}
		{const { use } = $derived(f)}
		{#if nobody(f)}
			<Said nothing={use.coverage.notes[0] ?? 'Nothing is known of this period.'} height={300} />
		{:else if use.in.rate > 0 && use.out.rate > 0}
			<RateChart
				series={seriesFrom(f)}
				rate={{ in: use.in.rate, out: use.out.rate }}
				bind:at
				label="{use.circuit.name} against its rate"
				height={phone.current ? 330 : 400}
				gap={use.coverage.status === 'complete' ? '' : gapWords(f.info)}
			/>
		{:else}
			<Said
				nothing="Nobody has said how fast this circuit is, so there is nothing to hold it against."
				height={300}
			/>
		{/if}
	{/snippet}
</Panel>
<Panel
	title="When it will be full"
	span={4}
	ask={forecast}
	height={phone.current ? 340 : 420}
	table={ofDays}
>
	{#snippet tools()}
		<div class="seg small">
			{#each DIRS as d (d)}
				<button aria-pressed={shown === d} onclick={() => (way = d)}>
					{d === 'in' ? 'In' : 'Out'}
				</button>
			{/each}
		</div>
	{/snippet}
	{#snippet children(f)}<TrendChart forecast={f} dir={shown} />{/snippet}
</Panel>
<RankPanel title="Applications on it" field="app" name="Application" of="bits_per_second" />
<RankPanel title="Hosts here" field="near.host" name="Host" of="bits_per_second" />
<RankPanel title="Hosts at the other end" field="far.host" name="Host" of="bits_per_second" />
{#if forecast.data && forecast.data.beside.length > 0}
	<Panel
		title="Circuits of the same site"
		note={forecast.data.use.site.name}
		span={12}
		ask={forecast}
	>
		{#snippet children(f)}
			{#each [f.use, ...f.beside] as u (u.circuit.id)}
				<Circuit
					name={u.circuit.name}
					detail={`${u.circuit.backup ? 'Backup' : 'Main'}, ${detailOf(u)}`}
					rate={u.in.rate > 0 && u.in.rate === u.out.rate ? u.in.rate : null}
					in={{ p95: u.in.p95, peak: u.in.peak }}
					out={{ p95: u.out.p95, peak: u.out.peak }}
					full={fullOf(u)}
					{...link(u)}
				/>
			{/each}
		{/snippet}
	</Panel>
{/if}
<p class="more">
	<a href={focus.href('/explore/line')}>{name} in Explore: what filled it, by application</a>
</p>

<style>
	.more {
		grid-column: 1 / -1;
		margin: -4px 0 0;
		font-size: 13.5px;
	}
</style>
