<script lang="ts">
	/** Who sends how much to whom, and the pairs that share the most. A click on either chooses both ends. */
	import type { Snippet } from 'svelte';
	import { chart, useAnswer } from '#lib/ask/ask.ts';
	import type { Seen } from '#lib/charts/known.ts';
	import RankBars from '#lib/charts/RankBars.svelte';
	import ChartPanel from '#lib/explore/ChartPanel.svelte';
	import Choice from '#lib/explore/Choice.svelte';
	import Choices from '#lib/explore/Choices.svelte';
	import { measure, MEASURES } from '#lib/explore/choices.ts';
	import { oneOf } from '#lib/explore/fields.ts';
	import RankPanel from '#lib/explore/RankPanel.svelte';
	import TrafficPanel from '#lib/explore/TrafficPanel.svelte';
	import { plural } from '#lib/format.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { learn } from '#lib/state/names.svelte.ts';
	import { ofGrid } from '#lib/table/numbers.ts';
	import Headline from './Headline.svelte';
	import {
		inOrder,
		isAbout,
		isCut,
		isLargest,
		isLit,
		isOwn,
		keyIn,
		larger,
		ofPairs,
		ORDERS,
		PAIRS,
		pairsOf,
		square,
		withPair,
		type Kind
	} from './matrix.ts';
	import Matrix from './Matrix.svelte';
	import PairCard from './PairCard.svelte';

	/** `views` stand under the headline. */
	let { kind, views }: { kind: Kind; views: Snippet } = $props();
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
	/** From one to another: that has no in and out, so it is always asked for both. */
	const question = $derived.by(() => {
		const q = chart({
			kind: 'cross',
			group_by: [`src.${kind.field}`, `dst.${kind.field}`],
			limit: most,
			measure: measure(),
			direction: 'both'
		});
		return { ...q, selection: (q.selection ?? []).filter((t) => !isOwn(kind, t)) };
	});
	const cross = useAnswer(() => question);
	const gridOf = $derived((a: Seen) => square(a, order));
	const near = $derived(focus.picked(kind.near));
	const far = $derived(focus.picked(kind.far));
	/** Both ends are chosen, and the pair counts both ways. Only one: the rows and the columns of it. */
	const chosen = $derived(near.length > 0 && far.length > 0);
	const pick = (a: Seen) => (one: string, other: string) => {
		const { choices } = focus.view;
		const [from, to] = inOrder(
			a,
			choices.some((c) => !isOwn(kind, c.term)),
			one,
			other
		);
		const g = gridOf(a);
		for (const [field, id] of [
			[kind.near, from],
			[kind.far, to]
		] as const) {
			const name = keyIn(g, id)?.name;
			if (name) learn(field, id, name);
		}
		focus.set({ choices: withPair(choices, kind, from, to) });
	};
	/** Both ends can be the same one. */
	const hostsOf = $derived((ids: readonly string[], more = '') => {
		const g = answer && gridOf(answer);
		const name = g && keyIn(g, ids[0])?.name;
		return ids.length === 1 && name && near[0] !== far[0]
			? `Hosts: ${name}`
			: more
				? 'Hosts at the other end'
				: 'Hosts';
	});
	const title = $derived(`From ${kind.one} to ${kind.one}`);
	const wide = $derived(most > HALF);
	const answer = $derived(cross.data);
	const about = $derived(isAbout(kind, focus.terms));
	const top = $derived(answer ? pairsOf(kind, gridOf(answer)).filter(about) : []);
	const more = $derived(answer ? larger(kind, answer, gridOf(answer), about) : '');
	const cut = $derived(answer !== undefined && isCut(gridOf(answer)));
	const sure = $derived(answer === undefined || isLargest(gridOf(answer), top));
</script>

<Headline
	{kind}
	ask={cross}
	pair={top[0]}
	{sure}
	larger={more}
	one={!chosen && near.length + far.length > 0}
	{cut}
/>
{@render views()}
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
		label="Color scale"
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
			<Matrix
				caption={title}
				grid={gridOf(a)}
				measure={a.measure}
				byRow={color === 'row'}
				{near}
				{far}
				field={kind.field}
				onpick={pick(a)}
			/>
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
			note={`${cut ? `Of the ${kind.many} shown. ` : ''}In: what the first name receives`}
			height={420}
			ask={cross}
			{question}
			pin={{ source: 'query', visual: PAIRS, ask: () => ({ ...question }) }}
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
						pick(a)(from, to);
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
