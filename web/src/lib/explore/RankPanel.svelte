<script lang="ts">
	/** A ranking by any field. It keeps its rows after a click, and offers more of them. */
	import { chart, useAnswer, type Answer, type Question } from '../ask/ask.ts';
	import { shorter } from '../charts/graph/draw.ts';
	import RankBars from '../charts/RankBars.svelte';
	import { ranked, restWords, type Ranked } from '../charts/series.ts';
	import { count, type Measure } from '../format.ts';
	import { pageAt, toHost } from '../entity/open.ts';
	import Both from '../frame/Both.svelte';
	import { focus } from '../state/focus.svelte.ts';
	import type { Term } from '../state/terms.ts';
	import { ofRanking } from '../table/numbers.ts';
	import ChartPanel from './ChartPanel.svelte';
	import { measure } from './choices.ts';
	import { bothEnds, worded } from './fields.ts';
	import { pickOf } from './pick.ts';

	interface Props {
		title: string;
		field: string;
		/** The head of the first column of its table. */
		name: string;
		note?: string;
		span?: number;
		height?: number;
		steps?: readonly number[];
		start?: number;
		/** A small line in each row. */
		trend?: boolean;
		/** Different hosts are counted in one direction, and the bars have none. */
		of?: Measure;
		order?: NonNullable<Question['order']>;
		direction?: 'in' | 'out';
		full?: string;
		/** One more term, beside the selection of the page. */
		also?: Term | undefined;
	}
	let {
		title,
		field,
		name,
		note,
		span = 4,
		height,
		steps = [5, 8, 12, 20, 50],
		start = 8,
		trend = false,
		of,
		order,
		direction,
		full,
		also
	}: Props = $props();
	/** `start` is only the number of rows to begin with. */
	// svelte-ignore state_referenced_locally
	let rows = $state(start);
	const unit = $derived(of ?? measure());
	const asked = $derived(
		chart(
			{
				kind: 'ranking',
				group_by: [field],
				...bothEnds([field]),
				limit: rows,
				measure: unit,
				...(trend ? { trend } : {}),
				...(order ? { order } : {}),
				...(direction ? { direction } : {})
			},
			field
		)
	);
	const question = $derived(
		also ? { ...asked, selection: [...(asked.selection ?? []), also] } : asked
	);
	const answer = useAnswer(() => question);
	const isHost = $derived(field.endsWith('host'));
	/** A number of hosts has one bar: it takes the place of in, which way it was asked for. */
	const rowsOf = (a: Answer): Ranked[] =>
		ranked(worded(a)).map((r) => ({
			...r,
			name: isHost ? shorter(r.name) : r.name,
			...(a.measure === 'hosts' ? { in: r.in === undefined ? r.out : r.in, out: undefined } : {})
		}));
	/** What was chosen of its own field is left out of the question. So the rows are no answer about that choice. */
	const about = $derived(focus.picked(field).length > 0 ? 'Not only your choice' : undefined);
	const href = (id: string): string | undefined => (isHost ? undefined : pageAt(field, id));
</script>

<ChartPanel
	{title}
	note={[note, about].filter(Boolean).join('. ') || undefined}
	{span}
	{...height ? { height } : {}}
	ask={answer}
	{question}
	empty={(a) => a.rows.length === 0}
	{steps}
	bind:step={rows}
	table={(a) => ofRanking(worded(a), name)}
	{...full ? { full } : {}}
>
	{#snippet children(a)}
		<RankBars
			rows={rowsOf(a)}
			measure={a.measure}
			rest={a.measure === 'hosts'
				? a.rest.count > 0
					? `${count(a.rest.count)} more`
					: undefined
				: restWords(a)}
			single={a.measure === 'hosts'}
			picked={focus.picked(field)}
			onpick={pickOf(field)}
			{href}
			onopen={isHost ? toHost : undefined}
		/>
		<Both of={a} />
	{/snippet}
</ChartPanel>
