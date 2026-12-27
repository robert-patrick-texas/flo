<script lang="ts">
	/** Who stands at the other end on the Internet: by provider, or by AS number. */
	import { useAnswer } from '#lib/ask/ask.ts';
	import RankBars from '#lib/charts/RankBars.svelte';
	import { ranked, restWords } from '#lib/charts/series.ts';
	import ChartPanel from '#lib/explore/ChartPanel.svelte';
	import { worded } from '#lib/explore/fields.ts';
	import { pickOf } from '#lib/explore/pick.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { ofRanking } from '#lib/table/numbers.ts';
	import { online } from './internet.ts';

	interface Props {
		title: string;
		field: string;
		/** The head of the first column of its table. */
		name: string;
		note?: string;
		height?: number;
	}
	let { title, field, name, note, height = 300 }: Props = $props();
	let rows = $state(5);
	const question = $derived(
		online({ kind: 'ranking', group_by: [field], limit: rows, trend: true }, field)
	);
	const answer = useAnswer(() => question);
</script>

<ChartPanel
	{title}
	{note}
	span={4}
	{height}
	ask={answer}
	{question}
	empty={(a) => a.rows.length === 0}
	steps={[5, 10, 20, 50]}
	bind:step={rows}
	table={(a) => ofRanking(worded(a), name)}
>
	{#snippet children(a)}
		<RankBars
			rows={ranked(worded(a))}
			measure={a.measure}
			rest={restWords(a)}
			picked={focus.picked(field)}
			onpick={pickOf(field)}
		/>
	{/snippet}
</ChartPanel>
