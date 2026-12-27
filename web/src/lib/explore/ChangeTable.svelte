<script lang="ts">
	/** Changes by percent, with the two figures that each one comes from. A click on a head sorts, on a name narrows. */
	import type { Schema } from '../api/client.ts';
	import type { Ranked } from '../charts/series.ts';
	import { signed, words, type Measure } from '../format.ts';
	import { hasGap, sure, unsure } from '../frame/states.ts';
	import DataTable, { type Col } from '../table/DataTable.svelte';
	import { changeOf, shareWords } from '../charts/change.ts';

	interface Props {
		rows: readonly Ranked[];
		measure: Measure;
		/** The head of the first column. */
		name: string;
		info: Schema['Info'];
		before: Schema['Info'] | undefined;
		picked?: readonly string[];
		onpick: (id: string, name: string) => void;
	}
	let { rows, measure, name, info, before, picked = [], onpick }: Props = $props();
	const doubt = $derived(unsure(info, before));
	const gap = $derived(hasGap(info, before));
	const cols = $derived<Col<Ranked>[]>([
		{ id: 'name', name, cell: who, sort: (r) => r.name },
		{
			id: 'was',
			name: 'Before',
			text: (r) => words(changeOf(r, measure).was, measure),
			sort: (r) => changeOf(r, measure).was,
			right: true
		},
		{
			id: 'now',
			name: 'Now',
			text: (r) => words(changeOf(r, measure).now, measure),
			sort: (r) => changeOf(r, measure).now,
			right: true
		},
		{
			id: 'by',
			name: 'Change',
			text: (r) => {
				const { by } = changeOf(r, measure);
				return by === null ? 'not known' : signed(by, measure);
			},
			sort: (r) => changeOf(r, measure).by,
			right: true,
			minor: true
		},
		{
			id: 'share',
			name: 'Percent',
			text: (r) => shareWords(changeOf(r, measure)),
			sort: (r) => changeOf(r, measure).share,
			right: true
		}
	]);
</script>

{#snippet who(r: Ranked)}
	<button class="quiet" aria-pressed={picked.includes(r.id)} onclick={() => onpick(r.id, r.name)}>
		{r.name}
	</button>
	{#if r.detail}<small>{r.detail}</small>{/if}
	{#if gap(r)}<small>With a gap in its data</small>{/if}
{/snippet}

<p class={{ unsure: doubt }}>
	{#if doubt}<b aria-hidden="true">▲</b> Not sure: {doubt}{:else if before}{sure(info, before)}{/if}
</p>
<DataTable
	caption="Changes by percent"
	{cols}
	{rows}
	key={(r) => r.id}
	first={18}
	chosen={(r) => picked.includes(r.id)}
/>

<style>
	p {
		margin: 0 0 4px;
		color: var(--ink-muted);
		font-size: 12.5px;
	}
	.unsure {
		color: var(--ink-warning);
	}
	.quiet {
		margin-left: -6px;
		min-height: max(20px, var(--touch));
	}
	small {
		color: var(--ink-muted);
		font-size: 12px;
	}
</style>
