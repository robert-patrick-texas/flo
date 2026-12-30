<script lang="ts">
	/** The shape of both periods of a comparison. Their points must be of one length, or the same hour would stand at two places. */
	import { chart, useAnswer, type Answered } from '../ask/ask.ts';
	import { seriesOf } from '../charts/series.ts';
	import { troubleOf } from '../frame/states.ts';
	import { focus } from '../state/focus.svelte.ts';
	import { exact, partOf, sameTime } from '../state/terms.ts';
	import { DAY } from '../time.ts';
	import { measure } from './choices.ts';
	import { otherOf } from './compare.ts';
	import { watch } from './pages.svelte.ts';
	import { phone } from './screen.ts';
	import TwoPeriods from './TwoPeriods.svelte';

	/** The totals of both. Their periods are the very ones to draw. */
	let { amounts }: { amounts: Answered } = $props();
	const shape = $derived(chart({ kind: 'series', measure: measure() }));
	const mine = $derived(partOf(amounts.info));
	const other = $derived(otherOf(amounts.before));
	const now = useAnswer(() => shape);
	/**
	 * The API takes no longer step than a day (contract/openapi/query.yaml). For periods of years it chooses one of a week by
	 * itself, and both are equally long.
	 */
	const by = (step: number): { step?: number } => (step > DAY / 1000 ? {} : { step });
	const was = useAnswer(() => {
		const step = now.data?.info.step;
		return other && step ? { ...shape, time: exact(other), ...by(step) } : null;
	});
	const fresh = <T,>(q: { data: T | undefined; isPlaceholderData: boolean }): T | undefined =>
		q.isPlaceholderData ? undefined : q.data;
	const theirs = $derived(other ? fresh(was) : undefined);
	/** The minutes of an old period are gone, and its points are hours. Then this one is asked for hours too. */
	const longer = $derived(
		theirs && now.data && theirs.info.step !== now.data.info.step ? theirs.info.step : undefined
	);
	const again = useAnswer(() =>
		mine && longer ? { ...shape, time: exact(mine), ...by(longer) } : null
	);
	watch(now, was, again);
	const waits = $derived(now.isFetching || was.isFetching || again.isFetching);
	/** Each minute brings new times. The two that belong together stay until the next two are here. */
	let last: { key: string; now: Answered; before: Answered } | null = null;
	const pair = $derived.by(() => {
		const { compare, time } = amounts.asked;
		const key = JSON.stringify([shape, compare?.with, compare?.period?.from]);
		const same = longer ? fresh(again) : fresh(now);
		if (theirs && same && same.info.step === theirs.info.step && sameTime(time, shape.time))
			last = { key, now: same, before: theirs };
		else if (!waits || last?.key !== key) last = null;
		return last;
	});
	const shown = $derived(pair?.now ?? now.data);
	const failed = $derived(now.error ?? (other && was.error) ?? (longer ? again.error : null));
	function retry(): void {
		for (const q of [now, was, again]) if (q.error) void q.refetch();
	}
</script>

{#if failed}
	{const trouble = $derived(troubleOf(failed))}
	<p role="alert">
		{now.error ? 'The chart did not load.' : 'The line of the other period did not load.'}
		{trouble.title}
		{#if !trouble.refused}<button class="control" onclick={retry}>Try again</button>{/if}
	</p>
{:else if other && !pair}
	<p>
		{waits
			? 'The line of the other period is on its way.'
			: 'The two periods have points of different lengths, so the other one has no line.'}
	</p>
{/if}
{#if shown}
	<TwoPeriods
		now={seriesOf(shown)}
		before={pair ? seriesOf(pair.before) : null}
		mode={focus.view.direction}
		height={phone.current ? 240 : 300}
	/>
{/if}

<style>
	p {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 4px 12px;
		margin: 0 0 8px;
		color: var(--ink-secondary);
		font-size: 13px;
	}
	[role='alert'] {
		color: var(--ink-error);
	}
</style>
