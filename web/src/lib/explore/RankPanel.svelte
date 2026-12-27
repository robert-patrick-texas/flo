<script lang="ts">
	/** A ranking by any field. It keeps its rows after a click, and offers more of them. */
	import { chart, type Answer, type Question } from '../ask/ask.ts';
	import RankBars from '../charts/RankBars.svelte';
	import { ranked, restWords, type Ranked } from '../charts/series.ts';
	import { count, type Measure } from '../format.ts';
	import { linkOf } from '../links.ts';
	import { focus } from '../state/focus.svelte.ts';
	import type { Term } from '../state/terms.ts';
	import { ofRanking } from '../table/numbers.ts';
	import ChartPanel from './ChartPanel.svelte';
	import { measure } from './choices.ts';
	import { worded } from './fields.ts';
	import { byEnd } from './hosts.ts';
	import { useEnds } from './pages.svelte.ts';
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
	const answer = useEnds(() => question);
	/** Of several questions none has all the rows, so the menu offers only the numbers that are here. */
	const single = $derived(byEnd(question).length === 1);
	const isHost = $derived(field.endsWith('host'));
	/** The first word of a host name says the machine, and its address follows. The table has the whole name. */
	const shorter = (name: string): string =>
		isHost && /[a-z]/i.test(name) && !name.includes(':') ? (name.split('.')[0] ?? name) : name;
	/** A number of hosts has one bar: it takes the place of in, which way it was asked for. */
	const rowsOf = (a: Answer): Ranked[] =>
		ranked(worded(a)).map((r) => ({
			...r,
			name: shorter(r.name),
			...(a.measure === 'hosts' ? { in: r.in === undefined ? r.out : r.in, out: undefined } : {})
		}));
	/** The page of a host would have its address in its own address. A click here narrows to the host, and shows it. */
	const href = (id: string): string | undefined => (isHost ? undefined : linkOf(field, id));
</script>

<ChartPanel
	{title}
	{note}
	{span}
	{...height ? { height } : {}}
	ask={answer}
	{...single ? { question } : {}}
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
		/>
	{/snippet}
</ChartPanel>
