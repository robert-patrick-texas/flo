<script lang="ts">
	/** One collector: what it takes in, where records can get lost, how fast they can be found, and its machine. */
	import { api, type Schema } from '../api/client.ts';
	import { useGet } from '../ask/ask.ts';
	import { count, percent, plural } from '../format.ts';
	import Said from '../frame/Said.svelte';
	import { troubleOf } from '../frame/states.ts';
	import Waiting from '../frame/Waiting.svelte';
	import { rooted } from '../root.ts';
	import { focus } from '../state/focus.svelte.ts';
	import Badge from './Badge.svelte';
	import { diskTiles, limitLine } from './disk.ts';
	import { countedUpTo, tunnelsUpTo } from './enterprise.ts';
	import LineChart from './LineChart.svelte';
	import Tiles, { type Tile } from './Tiles.svelte';
	import { milliseconds, perSecond, size } from './words.ts';
	import { at } from '../time.ts';

	let { collector: c }: { collector: Schema['Collector'] } = $props();
	/** From here on a machine needs a look (docs/design/components.md). */
	const FULL = 85;
	const last = $derived(focus.option('last') ?? '24h');
	const series = useGet(
		() => ['collectors', c.id, last],
		(signal) =>
			api.GET('/collectors/{id}/series', {
				params: { path: { id: c.id }, query: { last } },
				signal
			})
	);
	/** The time that all five graphs mark. */
	let moment = $state<number | null>(null);
	const pct = (v: number | null | undefined): string =>
		v == null ? 'no data' : `${Math.round(v)}%`;
	const bad = (n: number): Tile['tone'] => (n > 0 ? 'error' : undefined);
	const tiles: Tile[] = $derived([
		{ name: 'Records now', value: count(c.records_per_second), note: 'a second' },
		{ name: 'Average', value: count(c.average), note: 'a second, past day' },
		{ name: 'Highest 10 seconds', value: count(c.peak), note: at(c.peak_at) },
		{
			name: 'Dropped by the kernel',
			value: count(c.kernel_drops_hour),
			note: 'packets in the past hour',
			tone: bad(c.kernel_drops_hour)
		},
		{
			name: 'Given up',
			value: count(c.not_stored_hour),
			note: 'records in the past hour: the spool was full',
			tone: bad(c.not_stored_hour)
		},
		{
			name: 'Unknown senders',
			value: count(c.unknown_hour),
			note: 'packets in the past hour',
			href: rooted('/admin/routers')
		},
		{
			name: 'Spool',
			value: size(c.spool_bytes),
			note: `${plural(c.spool_records, 'record')} of ${size(c.spool_limit)}`,
			tone: c.spool_limit > 0 && c.spool_bytes / c.spool_limit >= 0.5 ? 'error' : undefined
		},
		{ name: 'To write to the database', value: milliseconds(c.write_ms) },
		{ name: 'Arrival to searchable', value: milliseconds(c.searchable_ms) },
		countedUpTo(c.servers_counted),
		...tunnelsUpTo(c.tunnels_counted),
		...diskTiles(c),
		{
			name: 'Buffer for packets',
			value: size(c.buffer_got),
			note: `${size(c.buffer_asked)} asked`,
			tone: c.buffer_got < c.buffer_asked ? 'attention' : undefined
		}
	]);
	const machine = $derived(
		(
			[
				['Processor', 'cpu'],
				['Memory', 'memory'],
				['Disk', 'disk'],
				['Spool', 'spool']
			] as const
		).map(([name, key]) => {
			const values = series.data?.[key] ?? [];
			return { name, values, limit: key === 'disk' ? limitLine(c) : FULL };
		})
	);
	/** The API warns of the disk itself: flo fills it up to its limit. */
	const full = $derived(
		machine
			.filter((m) => m.name !== 'Disk' && (m.values.findLast((v) => v !== null) ?? 0) >= FULL)
			.map((m) => m.name)
	);
</script>

<section aria-label="Collector {c.name}">
	<h2>
		{c.name}
		<Badge tone="neutral" text={c.role === 'primary' ? 'Primary' : 'Backup'} />
		<small>flo {c.version}. Last report {at(c.newest)}</small>
	</h2>
	{#each [...c.warnings, ...full.map((f) => `${f} is over ${FULL}%.`)] as w, i (i)}
		<p class="warning"><span aria-hidden="true">▲</span> {w}</p>
	{/each}
	<Tiles {tiles} />
	<div class="t-panel charts">
		{#if series.error}
			<Said trouble={troubleOf(series.error)} height={200} again={() => void series.refetch()} />
		{:else if !series.data}<Waiting height={200} />
		{:else}
			{const start = $derived(Date.parse(series.data.start))}
			{const step = $derived(series.data.step)}
			<div class="wide">
				<LineChart
					label="Records a second"
					{start}
					{step}
					height={190}
					bind:at={moment}
					say={perSecond}
					mark={count}
					lines={[
						{ name: 'mean', values: series.data.records },
						{ name: 'highest 10 seconds', values: series.data.peak, thin: true }
					]}
				/>
			</div>
			{#each machine as m (m.name)}
				<LineChart
					label={m.name}
					{start}
					{step}
					top={100}
					limit={m.limit}
					bind:at={moment}
					say={pct}
					mark={pct}
					lines={[{ name: m.name, values: m.values }]}
				/>
			{/each}
			<p class="key">
				The dashed line is {percent(FULL / 100)}: from there on it needs a look. {#if c.limit_by && c.limit_by !== 'max_size'}On
					the disk it is the limit retention.{c.limit_by}: there flo begins to remove data early.{/if}
			</p>
		{/if}
	</div>
</section>

<style>
	section {
		margin-bottom: 20px;
	}
	h2 {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 4px 10px;
		margin: 0 0 10px;
		font: 600 17px/24px var(--font-body);
		letter-spacing: 0;
	}
	small {
		color: var(--ink-secondary);
		font-size: 13px;
		font-weight: 400;
	}
	.warning {
		margin: 0 0 8px;
		color: var(--ink-error);
	}
	.charts {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(min(236px, 100%), 1fr));
		gap: 18px 24px;
		margin-top: 12px;
		padding: 14px 16px;
		border-radius: min(var(--radius-small), 8px);
	}
	.wide,
	.key {
		grid-column: 1 / -1;
	}
	.key {
		margin: 0;
		color: var(--ink-muted);
		font-size: 12px;
	}
</style>
