<script lang="ts">
	/** Which sites would gain from an Internet exit of their own: what crosses a data center only to leave again. */
	import { api, type Schema } from '#lib/api/client.ts';
	import { useGet } from '#lib/ask/ask.ts';
	import Load from '#lib/charts/Load.svelte';
	import { percent, plural, words } from '#lib/format.ts';
	import Panel from '#lib/frame/Panel.svelte';
	import { pageOf } from '#lib/entity/open.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import DataTable, { type Col } from '#lib/table/DataTable.svelte';
	import { points } from '#lib/time.ts';
	import { forExits, notesOf, providersIn } from './internet.ts';

	type Exit = Schema['SiteExit'];
	const chosen = $derived(forExits(focus.terms));
	const body = $derived({ ...focus.ask(), selection: chosen.terms });
	const exits = useGet(
		() => ['internet', 'exits', body],
		(signal) => api.POST('/internet/exits', { body, signal })
	);
	let most = $state(10);
	const cols: Col<Exit>[] = [
		{ id: 'site', name: 'Site', cell: site, sort: (e) => e.site.name },
		{ id: 'fills', name: 'Fills its circuit', cell: fills, sort: (e) => e.circuit_share },
		{ id: 'share', name: 'Part of its traffic', cell: part, sort: (e) => e.internet_share },
		{
			id: 'p95',
			name: '95th percentile',
			text: (e) => (e.internet_p95 === null ? 'not known' : `${words(e.internet_p95)} ${e.way}`),
			sort: (e) => e.internet_p95,
			right: true
		},
		{
			id: 'rate',
			name: 'Main circuit',
			text: (e) => (e.rate === null ? 'not known' : words(e.rate)),
			sort: (e) => e.rate,
			right: true,
			minor: true
		},
		{
			id: 'through',
			name: 'Through',
			text: (e) => e.through?.name ?? 'not known',
			href: (e) => e.through && pageOf(e.through),
			sort: (e) => e.through?.name,
			minor: true
		},
		{ id: 'providers', name: 'Goes to', text: (e) => providersIn(e), minor: true }
	];
	const wide = (share: number): string => `${Math.min(100, share * 100)}%`;
	const own = $derived(exits.data?.own ?? []);
</script>

{#snippet site(e: Exit)}
	<a href={pageOf(e.site)}>{e.site.name}</a>
	{#if e.site.detail}<small>{e.site.detail}</small>{/if}
	{#if e.measured < 1}<small class="short">
			<span aria-hidden="true">◆</span>
			{e.measured === 0
				? 'One direction was never measured'
				: `Measured for ${percent(e.measured)} of the period`}
		</small>{/if}
{/snippet}
{#snippet fills(e: Exit)}
	{#if e.circuit_share === null}<span class="none">not known</span>
	{:else}<span class="bar">
			<i style:width={wide(e.circuit_share)}></i>
			<b><Load share={e.circuit_share} /></b>
		</span>{/if}
{/snippet}
{#snippet part(e: Exit)}
	{#if e.internet_share === null}<span class="none" title={e.why}>not known</span>
	{:else}<span class="bar">
			<i class="part" style:width={wide(e.internet_share)}></i>
			<b>{percent(e.internet_share)}</b>
		</span>{/if}
{/snippet}

<Panel
	title="Sites that would gain from their own Internet exit"
	note={chosen.left
		? 'Only the sites of the selection count here'
		: 'What crosses a data center only to leave again'}
	ask={exits}
	height={300}
	empty={(x) => x.items.length === 0 && own.length === 0 && x.info.coverage.status === 'complete'}
	steps={[5, 10, 20, 50, 100, 250, 1000]}
	bind:step={most}
	stepNames={['Fewer sites', 'More sites']}
	table={(x) => ({
		columns: [
			{ name: 'Site' },
			{ name: 'In words' },
			{ name: '95th percentile', measure: 'bits_per_second' },
			{ name: 'Direction' },
			{ name: 'Main circuit', measure: 'bits_per_second' },
			{ name: 'Through' }
		],
		rows: x.items.map((e) => ({
			href: pageOf(e.site),
			cells: [e.site.name, e.why, e.internet_p95, e.way, e.rate, e.through?.name ?? null]
		}))
	})}
>
	{#snippet children(x)}
		<DataTable
			caption="Each site and its circuit"
			{cols}
			rows={x.items.slice(0, most)}
			key={(e) => e.site.id}
			height={440}
			nothing="No site here reaches the Internet through a data center."
		/>
		<p>
			{#if x.items.length > most}The first {most} of {plural(x.items.length, 'site')}.{/if}
			The part is of all that enters or leaves the site. Traffic with partners is not in it. The 95th
			percentile is of {points(x.mean_seconds)}, in the direction that fills the circuit more. An
			exit of its own would take it off the main circuit.
		</p>
		{#if own.length > 0}
			<p>
				{#each own.slice(0, 12) as s, i (s.id)}{i > 0 ? ', ' : ''}<a href={pageOf(s)}>
						{s.name}
					</a>{/each}
				{own.length > 12 ? `and ${own.length - 12} more have` : own.length > 1 ? 'have' : 'has'} a line
				to the Internet already.
			</p>
		{/if}
		{#each notesOf(x.info).slice(0, 3) as line, i (i)}<p>{line}</p>{/each}
	{/snippet}
</Panel>

<style>
	small {
		display: block;
		color: var(--ink-muted);
	}
	.short {
		color: var(--ink-attention);
	}
	.none {
		color: var(--ink-muted);
	}
	.bar {
		display: grid;
		grid-template-columns: minmax(60px, 180px) auto;
		gap: 10px;
		align-items: center;
		justify-content: start;
		position: relative;
	}
	i {
		grid-area: 1 / 1;
		display: block;
		height: 10px;
		min-width: 1px;
		border-radius: 0 2px 2px 0;
		background: var(--flow-in);
	}
	/* The rest of the circuit, or of the traffic. */
	.bar::before {
		grid-area: 1 / 1;
		content: '';
		height: 10px;
		border-radius: 2px;
		background: color-mix(in srgb, var(--ink) 8%, transparent);
	}
	.part {
		background: var(--flow-out);
	}
	b {
		grid-area: 1 / 2;
		font-weight: 600;
		font-variant-numeric: tabular-nums;
	}
	p {
		margin: 10px 0 0;
		color: var(--ink-secondary);
		font-size: 12.5px;
	}
</style>
