<script lang="ts">
	/** One connection over time: its inside, and each tunnel outside with a color of its own. Beside it, what it is used for. */
	import { api } from '#lib/api/client.ts';
	import { useAnswer, useGet } from '#lib/ask/ask.ts';
	import RankBars from '#lib/charts/RankBars.svelte';
	import { ranked, restWords } from '#lib/charts/series.ts';
	import Panel from '#lib/frame/Panel.svelte';
	import Said from '#lib/frame/Said.svelte';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { ofRanking } from '#lib/table/numbers.ts';
	import OverTime from './OverTime.svelte';
	import { insideTerm, linesOf, timesFor, type Dir, type Row } from './tunnels.ts';

	let { row }: { row: Row } = $props();
	const body = $derived({ time: focus.time, connection: row.id });
	const over = useGet(
		() => ['connections', 'compare', body],
		(signal) => api.POST('/connections/compare', { body, signal })
	);
	const DIRS: readonly [Dir, string][] = [
		['both', 'In and out'],
		['in', 'In'],
		['out', 'Out']
	];
	let dir = $state<Dir>('both');
	let most = $state(8);
	const question = $derived(
		row.typed
			? {
					view: 'counted' as const,
					kind: 'ranking' as const,
					measure: 'bits_per_second' as const,
					group_by: ['app'],
					limit: most,
					time: focus.time,
					selection: [insideTerm(row.typed)]
				}
			: null
	);
	const apps = useAnswer(() => question);
</script>

<Panel
	title="{row.now.connection.name} over time"
	note="In is what you receive from it"
	span={8}
	ask={over}
	height={300}
>
	{#snippet tools()}
		<div class="seg small" role="group" aria-label="Which way">
			{#each DIRS as [value, name] (value)}
				<button aria-pressed={dir === value} onclick={() => (dir = value)}>{name}</button>
			{/each}
		</div>
	{/snippet}
	{#snippet children(a)}
		{const now = $derived(a.items[0])}
		{const lines = $derived(now ? linesOf({ ...row, now }, dir) : [])}
		{#if lines[0]?.values.length}
			<OverTime {lines} series={timesFor(a, lines)} />
		{:else}
			<Said nothing="No full step of this period is over yet." height={260} />
		{/if}
	{/snippet}
</Panel>
<Panel
	title="What {row.now.connection.name} is used for"
	span={4}
	ask={apps}
	height={300}
	empty={(a) => a.rows.length === 0}
	{...question ? { question } : {}}
	steps={[5, 8, 20]}
	bind:step={most}
	table={(a) => ofRanking(a, 'Application')}
>
	{#snippet children(a)}
		<RankBars rows={ranked(a)} measure={a.measure} rest={restWords(a)} />
	{/snippet}
</Panel>
