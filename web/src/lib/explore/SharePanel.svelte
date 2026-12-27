<script lang="ts">
	/** The three largest values of a field, and all others, as shares of the whole. */
	import { chart, useAnswer } from '../ask/ask.ts';
	import { goto } from '$app/navigation';
	import { ranked, REST, restOf } from '../charts/series.ts';
	import Waffle from '../charts/Waffle.svelte';
	import { whole } from '../format.ts';
	import { focus } from '../state/focus.svelte.ts';
	import { ofRanking } from '../table/numbers.ts';
	import ChartPanel from './ChartPanel.svelte';
	import { explore, measure } from './choices.ts';
	import { worded, type FieldOf } from './fields.ts';
	import { pickOf } from './pick.ts';

	let { by }: { by: FieldOf } = $props();
	/** Four kinds of square can be told apart, and one of them is for the others. */
	const NAMED = 3;
	const question = $derived(
		chart({ kind: 'ranking', group_by: [by.id], limit: NAMED, measure: measure() }, by.id)
	);
	const answer = useAnswer(() => question);
	/** All values of the field: "all others" opens them too (R-17). */
	const all = $derived(explore('/rankings', { by: by.id }));
</script>

<ChartPanel
	title={by.name}
	span={4}
	height={180}
	ask={answer}
	{question}
	empty={(a) => a.rows.length === 0}
	table={(a) => ofRanking(worded(a), by.name)}
	full={all}
>
	{#snippet children(a)}
		{const rest = $derived(restOf(a))}
		<Waffle
			parts={[...ranked(worded(a)), ...(rest ? [rest] : [])].map((r) => ({
				id: r.id || REST,
				name: r.name,
				value: whole(r, a.measure)
			}))}
			measure={a.measure}
			picked={focus.picked(by.id)}
			onpick={(id, name) => (id === REST ? void goto(all) : pickOf(by.id)(id, name))}
		/>
	{/snippet}
</ChartPanel>
