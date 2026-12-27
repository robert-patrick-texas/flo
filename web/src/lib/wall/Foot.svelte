<script lang="ts">
	/** The last line of a wall: whether the numbers can be trusted, and which page this is. */
	import { chart, useAnswer, useStatus } from '../ask/ask.ts';
	import { covered } from '../format.ts';
	import { slight, troubleOf } from '../frame/states.ts';
	import { phone } from '../explore/screen.ts';
	import { clock, length, points } from '../time.ts';
	import { SECONDS, type Turns } from './turns.svelte.ts';

	interface Props {
		turns: Turns;
		names: readonly string[];
		now: number;
		/** There is no room for the name of each page. */
		narrow: boolean;
	}
	let { turns, names, now, narrow }: Props = $props();
	/** Older than this is no longer what the network does now. */
	const OLD = 5 * 60;
	const MOST_NAMES = 6;
	const all = useAnswer(() => chart({ kind: 'series', direction: 'both' }));
	const status = useStatus();
	const info = $derived(all.data?.info);
	const mark = $derived(
		info?.coverage.status === 'complete'
			? 'ok'
			: info?.coverage.status === 'none'
				? 'none'
				: slight(info)
					? 'little'
					: 'some'
	);
	/** The clock of this screen only measures how long ago the answer came. */
	const age = $derived(
		status.data?.age_seconds == null
			? null
			: status.data.age_seconds + Math.max(0, now - status.dataUpdatedAt) / 1000
	);
	/** Before the first flow, the newest one is of the year 1, and it has no age. */
	const never = $derived(status.data !== undefined && !(Date.parse(status.data.newest) > 0));
	const away = $derived(status.error ?? all.error);
	const short = $derived(narrow || names.length > MOST_NAMES);
	/** On a phone only the marks fit beside the coverage and the age. */
	const hides = $derived((i: number) => short && (phone.current || i !== turns.at));
</script>

<footer>
	<p role="status">
		{#if away}
			<span class="bad">
				▲ {troubleOf(away).title}
				{#if all.data}These numbers are from {clock(all.dataUpdatedAt)}.{/if}
			</span>
		{:else if info}
			<span><i class={mark}></i>{covered(info.coverage)}</span>
			{#if never}<span class="bad">▲ No flow has arrived yet</span>
			{:else if age !== null}
				<span class={{ bad: age > OLD }}>{age > OLD ? '▲ ' : ''}Newest data {length(age)} old</span>
			{/if}
			{#if !narrow && info.step}<span>{points(info.step)}</span>{/if}
		{/if}
	</p>
	{#if names.length > 1}
		<ol aria-label="Pages of this screen" class={{ short }}>
			{#each names as name, i (i)}
				<li class={{ on: i === turns.at }} aria-current={i === turns.at ? 'page' : undefined}>
					<span class="track">
						{#if i === turns.at}
							{#key turns.turn}
								<span
									class={['fill', { paused: turns.paused }]}
									style:animation-duration="{SECONDS}s"
								></span>
							{/key}
						{/if}
					</span>
					<span class={{ 'sr-only': hides(i) }}>{name}</span>
				</li>
			{/each}
		</ol>
	{/if}
</footer>

<style>
	footer {
		display: flex;
		align-items: end;
		justify-content: space-between;
		gap: 24px;
		min-width: 0;
		color: var(--ink-secondary);
		font-size: 12.5px;
		line-height: 18px;
		white-space: nowrap;
	}
	p {
		display: flex;
		flex: none;
		gap: 20px;
		margin: 0;
	}
	i {
		display: inline-block;
		width: 14px;
		height: 4px;
		margin-right: 7px;
		vertical-align: 3px;
	}
	.ok {
		background: var(--ink-good);
	}
	.little {
		background: var(--ink-muted);
	}
	.some {
		background: var(--ink-warning);
	}
	.none {
		background: var(--ink-error);
	}
	.bad {
		color: var(--ink-warning);
		font-weight: 600;
	}
	ol {
		display: flex;
		justify-content: end;
		gap: 14px;
		min-width: 0;
		margin: 0;
		padding: 0;
		list-style: none;
	}
	li {
		min-width: 28px;
		overflow: hidden;
		color: var(--ink-muted);
		text-overflow: ellipsis;
	}
	.short li:not(.on) {
		flex: 0 1 28px;
		min-width: 8px;
		padding-bottom: 18px;
	}
	.on {
		flex: none;
		max-width: 260px;
		color: var(--ink);
	}
	@media (max-width: 760px) {
		footer,
		p {
			gap: 12px;
		}
		.short {
			flex: 0 1 auto;
			gap: 4px;
		}
		.short li {
			flex: 0 1 28px;
			min-width: 8px;
			padding-bottom: 18px;
		}
	}
	.track {
		display: block;
		height: 2px;
		margin-bottom: 4px;
		overflow: hidden;
		background: var(--chart-grid);
	}
	.fill {
		display: block;
		height: 100%;
		background: var(--ink);
		transform-origin: left;
		animation: fill linear both;
	}
	.fill.paused {
		animation: none;
	}
	@keyframes fill {
		from {
			transform: scaleX(0);
		}
	}
</style>
