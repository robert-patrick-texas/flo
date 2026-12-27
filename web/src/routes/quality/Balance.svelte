<script lang="ts">
	/** Bytes that entered the network against bytes that left it. A large gap means that something counts twice, or not at all. */
	import type { Schema } from '#lib/api/client.ts';
	import { covered, percent, words } from '#lib/format.ts';
	import { missing } from '#lib/frame/states.ts';
	import { pageOf } from '#lib/entity/open.ts';
	import DataTable, { type Col } from '#lib/table/DataTable.svelte';

	let { balance }: { balance: Schema['Balance'] } = $props();
	type Row = Schema['BalanceRow'];
	const most = $derived(Math.max(balance.entered ?? 0, balance.left ?? 0, 1));
	const ways = $derived([
		{ name: 'Entered', value: balance.entered, out: false },
		{ name: 'Left', value: balance.left, out: true }
	]);
	const covers = $derived(balance.info.coverage);
	/** A router that was silent makes a gap that is no lost traffic. */
	const why = $derived(missing(balance.info));
	const verdict = $derived(
		covers.status === 'none' || balance.entered === null || balance.left === null
			? 'No data'
			: balance.gap === null
				? 'Nothing was seen to enter in this period.'
				: balance.gap === 0
					? 'As much left as entered.'
					: balance.gap > 0
						? `${percent(balance.gap)} of what entered was not seen leaving.`
						: `More left than entered, by ${percent(-balance.gap)}.`
	);
	const cols: Col<Row>[] = [
		{
			id: 'router',
			name: 'Router',
			text: (r) => r.router.name,
			href: (r) => pageOf(r.router),
			sort: (r) => r.router.name
		},
		{
			id: 'entered',
			name: 'Entered',
			text: (r) => words(r.entered, 'bytes'),
			sort: (r) => r.entered,
			right: true
		},
		{
			id: 'left',
			name: 'Left',
			text: (r) => words(r.left, 'bytes'),
			sort: (r) => r.left,
			right: true
		},
		{
			id: 'gap',
			name: 'Gap',
			text: (r) => (r.entered < r.left ? '−' : '') + words(Math.abs(r.entered - r.left), 'bytes'),
			sort: (r) => Math.abs(r.entered - r.left),
			right: true
		}
	];
</script>

<p class="verdict">{verdict}</p>
{#if covers.status !== 'complete'}
	<p class="why">
		{#if covers.status !== 'none'}{covered(covers)}, so a part of the gap can be missing data.{/if}
		{why.slice(0, 2).join(' ')}
		{#if why.length > 2}And {why.length - 2} more, above.{/if}
	</p>
{/if}
{#if covers.status !== 'none'}
	<div class="bars">
		{#each ways as w (w.name)}
			<span>{w.name}</span>
			<i class={{ stripe: w.out }} style:width="{((w.value ?? 0) / most) * 100}%"></i>
			<b>{words(w.value, 'bytes')}</b>
		{/each}
	</div>
	<p class="each">
		Traffic enters at one router and leaves at another, so the gap of one router is no fault.
	</p>
	<DataTable
		caption="Entered and left by router"
		{cols}
		rows={balance.routers}
		key={(r) => r.router.id}
		height={260}
		order="-gap"
		nothing="No router with a gap."
	/>
{/if}

<style>
	.verdict {
		margin: 0 0 8px;
		font-weight: 600;
	}
	.why {
		margin: 0 0 8px;
		color: var(--ink-attention);
		font-size: 13px;
	}
	.each {
		margin: 0 0 8px;
		font-size: 13px;
	}
	.bars {
		display: grid;
		grid-template-columns: max-content minmax(0, 1fr) max-content;
		gap: 5px 12px;
		align-items: center;
		margin-bottom: 12px;
	}
	i {
		--c: var(--flow-in);
		height: 14px;
		border-radius: 2px;
		background: var(--c);
	}
	i.stripe {
		--c: var(--flow-out);
	}
	b {
		text-align: right;
		font-weight: 600;
		font-variant-numeric: tabular-nums;
	}
</style>
