<script lang="ts">
	/** Is this usual? The traffic of the selection, hour by hour, beside the same hours of the four weeks before. */
	import { api } from '#lib/api/client.ts';
	import { useGet } from '#lib/ask/ask.ts';
	import Panel from '#lib/frame/Panel.svelte';
	import { missing } from '#lib/frame/states.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { when } from '#lib/time.ts';
	import { hourWords, hoursOf, ofUsual, verdict, type Usual } from './usual.ts';
	import UsualChart from './UsualChart.svelte';
	import { DIRS, type Dir } from './use.ts';

	let { span }: { span: number } = $props();
	const MEASURE = 'bits_per_second';
	/** Each way by itself. The page can ask for one of them already. */
	const { direction } = $derived(focus.view);
	let own = $state<Dir>('in');
	const dir = $derived(direction === 'in' || direction === 'out' ? direction : own);
	const body = $derived({ ...focus.ask(), direction: dir, measure: MEASURE } as const);
	const usual = useGet(
		() => ['capacity', 'usual', body],
		(signal) => api.POST('/capacity/usual', { body, signal })
	);
	let at = $state<number | null>(null);
	const saying = (u: Usual): string => {
		const i = at ?? u.value.findLastIndex((v) => v !== null);
		return i < 0 ? '' : `${when(hoursOf(u, MEASURE).time(i))}: ${hourWords(u, i, MEASURE)}`;
	};
</script>

<Panel
	title="Is this usual?"
	note="Each hour beside the same hour of the last 4 weeks"
	{span}
	ask={usual}
	pin={{ source: 'getUsual', ask: () => ({ ...body }) }}
	height={300}
	table={(u) => ofUsual(u, MEASURE)}
	empty={(u) => u.value.length === 0}
>
	{#snippet tools()}
		{#if direction !== 'in' && direction !== 'out'}
			<div class="seg small">
				{#each DIRS as d (d)}
					<button aria-pressed={dir === d} onclick={() => (own = d)}>
						{d === 'in' ? 'In' : 'Out'}
					</button>
				{/each}
			</div>
		{/if}
	{/snippet}
	{#snippet children(u)}
		<p><b>{verdict(u)}.</b></p>
		<p class="reading">{saying(u)}</p>
		<UsualChart usual={u} measure={MEASURE} bind:at {dir} />
		{#each missing(u.info).slice(0, 2) as line, i (i)}<p class="less">{line}</p>{/each}
	{/snippet}
</Panel>

<style>
	p {
		margin: 0;
		font-size: 13.5px;
		line-height: 19px;
	}
	.reading {
		min-height: 19px;
		color: var(--ink-secondary);
		font-size: 12.5px;
		font-variant-numeric: tabular-nums;
	}
	.less {
		color: var(--ink-attention);
		font-size: 12.5px;
	}
</style>
