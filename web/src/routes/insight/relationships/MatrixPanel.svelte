<script lang="ts">
	/** Who sends how much to whom, and the pairs that share the most. A click on either chooses both ends. */
	import { chart, useAnswer } from '#lib/ask/ask.ts';
	import HeatTable from '#lib/charts/HeatTable.svelte';
	import type { Seen } from '#lib/charts/known.ts';
	import RankBars from '#lib/charts/RankBars.svelte';
	import { idOf } from '#lib/charts/series.ts';
	import ChartPanel from '#lib/explore/ChartPanel.svelte';
	import Choice from '#lib/explore/Choice.svelte';
	import Choices from '#lib/explore/Choices.svelte';
	import { measure, MEASURES } from '#lib/explore/choices.ts';
	import { oneOf } from '#lib/explore/fields.ts';
	import RankPanel from '#lib/explore/RankPanel.svelte';
	import TrafficPanel from '#lib/explore/TrafficPanel.svelte';
	import { plural } from '#lib/format.ts';
	import { linkOf } from '#lib/links.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { learn } from '#lib/state/names.svelte.ts';
	import { ofGrid } from '#lib/table/numbers.ts';
	import Headline from './Headline.svelte';
	import { isLit, isOwn, ofPairs, ORDERS, pairsOf, square, withPair, type Kind } from './matrix.ts';
	import Matrix from './Matrix.svelte';
	import PairCard from './PairCard.svelte';

	let { kind }: { kind: Kind } = $props();
	/** A cell has room for its figure up to here. */
	const FIGURES = 13;
	/** Beside a larger matrix there is no room for the pairs. */
	const HALF = 60;
	/** `start` is only the number of rows to begin with: another kind makes another panel. */
	// svelte-ignore state_referenced_locally
	let most = $state(kind.start);
	let pairs = $state(12);
	const COLORS = [
		{ id: 'all', name: 'Whole table' },
		{ id: 'row', name: 'Each row' }
	] as const;
	const order = $derived(oneOf(ORDERS, focus.option('order'), 'volume').id);
	const color = $derived(oneOf(COLORS, focus.option('color'), 'all').id);
	const question = $derived.by(() => {
		const q = chart({
			kind: 'cross',
			group_by: [`src.${kind.field}`, `dst.${kind.field}`],
			limit: most,
			measure: measure()
		});
		return { ...q, selection: (q.selection ?? []).filter((t) => !isOwn(kind, t)) };
	});
	const cross = useAnswer(() => question);
	const page = (id: string): string | undefined => linkOf(kind.field, id);
	const gridOf = $derived((a: Seen) => square(a, order));
	const near = $derived(focus.picked(kind.near));
	const far = $derived(focus.picked(kind.far));
	/** Both ends are chosen, and the pair counts both ways. Only one: the rows and the columns of it. */
	const chosen = $derived(near.length > 0 && far.length > 0);
	const pick = (g: ReturnType<typeof gridOf>) => (from: string, to: string) => {
		for (const [field, id] of [
			[kind.near, from],
			[kind.far, to]
		] as const) {
			const name = [...g.rows, ...g.cols].find((k) => k.id === id && !k.rest)?.name;
			if (name) learn(field, id, name);
		}
		focus.set({ choices: withPair(focus.view.choices, kind, from, to) });
	};
	/** Both ends can be the same one. */
	const hostsOf = $derived((ids: readonly string[], more = '') => {
		const g = answer && gridOf(answer);
		const name = g && [...g.rows, ...g.cols].find((k) => k.id === ids[0] && !k.rest)?.name;
		return ids.length === 1 && name && near[0] !== far[0]
			? `Hosts: ${name}`
			: more
				? 'Hosts at the other end'
				: 'Hosts';
	});
	const title = $derived(`From ${kind.one} to ${kind.one}`);
	const wide = $derived(most > HALF);
	const answer = $derived(cross.data);
	const top = $derived(answer ? pairsOf(kind, gridOf(answer)) : []);
</script>

<Headline {kind} ask={cross} pair={top[0]} />
<Choices>
	<Choice
		label="Show"
		options={MEASURES}
		value={measure()}
		onchoose={(m) => focus.setOption('m', m === 'bits_per_second' ? null : m)}
	/>
	<Choice
		label="Order"
		options={ORDERS}
		value={order}
		onchoose={(o) => focus.setOption('order', o === 'volume' ? null : o)}
	/>
	<Choice
		label="Compare colors in"
		options={COLORS}
		value={color}
		onchoose={(c) => focus.setOption('color', c === 'all' ? null : c)}
	/>
</Choices>
<div class="grid">
	<ChartPanel
		{title}
		span={wide ? 12 : 8}
		height={620}
		ask={cross}
		{question}
		empty={(a) => a.rows.length === 0}
		steps={kind.steps}
		bind:step={most}
		stepNames={[`Fewer ${kind.many}`, `More ${kind.many}`]}
		table={(a) => ofGrid(gridOf(a), 'From', a.measure)}
	>
		{#snippet children(a)}
			{const g = $derived(gridOf(a))}
			{#if g.cols.length <= FIGURES && color === 'all'}
				<HeatTable
					caption={title}
					rowHead="From"
					rows={g.rows.map((k) => ({ id: idOf(k), name: k.name, href: page(k.id) }))}
					cols={g.cols.map((k) => ({ id: idOf(k), name: k.name }))}
					value={g.value}
					measure={a.measure}
					picked={[...near, ...far]}
					onpick={pick(g)}
				/>
			{:else}
				<Matrix
					caption={title}
					grid={g}
					measure={a.measure}
					byRow={color === 'row'}
					{near}
					{far}
					href={page}
					onpick={pick(g)}
				/>
			{/if}
		{/snippet}
	</ChartPanel>
	<div class="stack" style:--span={wide ? 12 : 4}>
		{#if answer && chosen}<PairCard
				{kind}
				grid={gridOf(answer)}
				{near}
				{far}
				measure={answer.measure}
			/>{/if}
		<ChartPanel
			title="Busiest pairs"
			note="In is to the first"
			height={420}
			ask={cross}
			{question}
			empty={() => top.length === 0}
			steps={[6, 12, 25, 50]}
			bind:step={pairs}
			stepNames={['Fewer pairs', 'More pairs']}
			table={(a) => ofPairs(top, a.measure)}
		>
			{#snippet children(a)}
				<RankBars
					rows={top.slice(0, pairs)}
					measure={a.measure}
					rest={top.length > pairs ? plural(top.length - pairs, 'more pair') : undefined}
					picked={top
						.filter((p) => chosen && isLit(near, far)(p.near.id, p.far.id))
						.map((p) => p.id)}
					onpick={(id) => {
						const [from = '', to = ''] = id.split(' ');
						pick(gridOf(a))(from, to);
					}}
				/>
			{/snippet}
		</ChartPanel>
	</div>
	{#if chosen}
		<TrafficPanel span={8} height={300} />
		<div class="stack">
			<RankPanel title={hostsOf(near)} field="near.host" name="Host" span={12} start={5} />
			<RankPanel title={hostsOf(far, 'other')} field="far.host" name="Host" span={12} start={5} />
		</div>
	{/if}
</div>
