<script lang="ts">
	/** The first line of a wall: which dashboard, about what, and the time. */
	import { periodName } from '../frame/periods.ts';
	import Mark from '../frame/Mark.svelte';
	import { selected } from '../frame/states.ts';
	import { focus } from '../state/focus.svelte.ts';
	import { clock, day, full, period } from '../time.ts';

	let { name, now }: { name: string; now: number } = $props();
	/** "Last 24 hours", or two exact times. */
	const time = $derived.by(() => {
		const { from, to } = focus.time;
		return from && to ? period(Date.parse(from), Date.parse(to)) : periodName(focus.time);
	});
	const about = $derived([...(focus.empty ? [] : [selected(focus.terms)]), time].join(', '));
	/** "Wed, Dec 16, 10:10 EST" without the time, which stands large before it. */
	const date = $derived(full(now).replace(`, ${clock(now)}`, ''));
</script>

<header>
	<span class="brand"><Mark size={19} />flo</span>
	<h1>{name}</h1>
	<span class="about">{about}</span>
	<time datetime={new Date(now).toISOString()} aria-label={full(now)} title={day(now)}>
		<b>{clock(now)}</b><span class="date">{date}</span>
	</time>
</header>

<style>
	header {
		display: flex;
		align-items: center;
		gap: 13px;
		min-width: 0;
		color: var(--ink-secondary);
		white-space: nowrap;
	}
	.brand {
		display: flex;
		align-items: center;
		gap: 6px;
		color: var(--ink);
		font-size: 20px;
		font-weight: 800;
		letter-spacing: -0.03em;
	}
	h1 {
		flex: 0 1 auto;
		min-width: 0;
		min-height: 0;
		padding-left: 13px;
		overflow: hidden;
		border-left: 1px solid var(--edge-control);
		font-size: 16px;
		font-weight: 600;
		letter-spacing: 0;
		line-height: 24px;
		overflow-wrap: normal;
		text-overflow: ellipsis;
		text-wrap: nowrap;
	}
	.about {
		flex: 0 4 auto;
		overflow: hidden;
		text-overflow: ellipsis;
	}
	time {
		margin-left: auto;
		font-variant-numeric: tabular-nums;
	}
	@media (max-width: 760px) {
		.about,
		.date {
			display: none;
		}
	}
	time b {
		margin-right: 9px;
		color: var(--ink);
		font-size: 21px;
		font-weight: 600;
	}
</style>
