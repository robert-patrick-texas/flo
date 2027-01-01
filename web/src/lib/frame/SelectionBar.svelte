<script lang="ts">
	/** Search and pickers, direction and time, the slider, and the note that is always there. */
	import { chart, moves, SETTLED, useAnswer, useStatus } from '../ask/ask.ts';
	import { seriesOf } from '../charts/series.ts';
	import TimeSlider from '../charts/TimeSlider.svelte';
	import { covered } from '../format.ts';
	import { focus } from '../state/focus.svelte.ts';
	import { STARTED } from '../state/names.svelte.ts';
	import { hasSize, partOf, sameTime, type Direction } from '../state/terms.ts';
	import { canIn, canLater, canOut } from '../state/window.ts';
	import { period, points } from '../time.ts';
	import Icon from './Icon.svelte';
	import Lost from './Lost.svelte';
	import PeriodPicker from './PeriodPicker.svelte';
	import Picker from './Picker.svelte';
	import { PICKERS } from './pickers.ts';
	import Pop from './Pop.svelte';
	import SearchBox from './SearchBox.svelte';
	import ShareButton from './ShareButton.svelte';
	import { briefAge, hasFlows } from './states.ts';

	const DIRECTIONS: readonly [Direction, string][] = [
		['both', 'In and out'],
		['in', 'Inbound'],
		['out', 'Outbound'],
		['total', 'Total']
	];
	const starters = [['', 'Started by anyone'], ...Object.entries(STARTED)] as [string, string][];
	let open = $state(false);

	/** A size belongs to a conversation, so no chart can answer. */
	const sized = $derived(hasSize(focus.terms));
	/** The slider always shows both directions of the whole period, whatever part and direction the page shows. */
	const whole = useAnswer(() =>
		sized ? null : chart({ kind: 'series', time: focus.view.whole, direction: 'both' })
	);
	const part = useAnswer(() => (sized ? null : chart({ kind: 'series', direction: 'both' })));
	/** An answer about two exact times is never asked again, so it does not know of newer data. The status does. */
	const status = useStatus();
	/** While another period loads, the old answers are about times that nobody asks for any more. */
	const info = $derived(
		part.data && sameTime(part.data.asked.time, focus.time) ? part.data.info : undefined
	);
	/** The exact times on show, from the answer or from the choice itself. */
	const times = $derived.by(() => {
		const { from, to } = info ?? focus.time;
		return from && to ? { from, to } : null;
	});
	const known = $derived(whole.data && sameTime(whole.data.asked.time, focus.view.whole));
	const series = $derived(whole.data ? seriesOf(whole.data) : null);
	/** The period of the slider: while another one loads, still the one before. */
	const slid = $derived(whole.data ? partOf(whole.data.info) : null);
	/** The period that the address asks for. Two exact times are known before the answer is here, and when it read nothing. */
	const all = $derived(known && slid && slid.to > slid.from ? slid : partOf(focus.view.whole));
	const windows = $derived.by(() => {
		if (!all) return null;
		// A period that follows the clock already ends with the newest full minute.
		if (moves(['query', { time: focus.view.whole }])) return { whole: all, newest: all.to };
		const at = [whole.data?.info.newest, status.data?.newest].map((t) => Date.parse(t ?? '') || 0);
		return { whole: all, newest: Math.max(...at) - SETTLED };
	});
	const now = $derived(focus.view.part ?? all);
	/** The period that can get longer or shorter. null: nobody knows yet how far. */
	const set = $derived(windows && now);
	const later = $derived(now !== null && windows !== null && canLater(now, windows));
	const started = $derived(focus.picked('initiator')[0] ?? '');
	const move = (by: 'earlier' | 'later' | 'in' | 'out') => (): void => {
		if (now && windows) focus.moved(by, now, windows);
	};
	/** The age grows while the page is open. The clock of the browser only measures how long that is. */
	let clock = $state(Date.now());
	$effect(() => {
		const timer = setInterval(() => (clock = Date.now()), 10_000);
		return () => clearInterval(timer);
	});
	const age = $derived(
		(info?.age_seconds ?? 0) + Math.max(0, clock - (part.data?.came ?? clock)) / 1000
	);
	const share = $derived(covered(info?.coverage));
	const mark = $derived(
		info?.coverage.status === 'complete' ? 'ok' : info?.coverage.status === 'none' ? 'none' : 'some'
	);
</script>

<section class={['bar', { open }]} aria-label="Selection">
	<div class="row">
		<SearchBox />
		<button class="control fold" aria-expanded={open} onclick={() => (open = !open)}>
			<Icon name="filter" size={16} />Narrow
		</button>
		<div class="picks">
			{#each PICKERS as p (p.name)}<Picker of={p} />{/each}
		</div>
	</div>
	<Lost />
	<div class="row two">
		<div class="seg" role="group" aria-label="Direction">
			{#each DIRECTIONS as [id, name] (id)}
				<button aria-pressed={focus.view.direction === id} onclick={() => focus.setDirection(id)}>
					{name}
				</button>
			{/each}
		</div>
		<div class="started">
			<Pop kind="menu" text={starters.find(([id]) => id === started)?.[1] ?? 'Started by anyone'}>
				{#snippet children(close)}
					{#each starters as [id, name] (id)}
						<button
							class="item"
							aria-pressed={id === started}
							onclick={() => (focus.choose('initiator', id === '' ? [] : [id]), close())}
						>
							{name}
						</button>
					{/each}
				{/snippet}
			</Pop>
		</div>
		<div class="when"><PeriodPicker {now} /></div>
		<div class="seg move" role="group" aria-label="Move in time">
			<button aria-disabled={!windows} onclick={move('earlier')} data-tip="Earlier">
				<Icon name="left" size={15} /><span class="sr-only">Earlier</span>
			</button>
			<button aria-disabled={!set || !canOut(set)} onclick={move('out')} data-tip="Zoom out">
				<span aria-hidden="true">−</span><span class="sr-only">Zoom out</span>
			</button>
			<button aria-disabled={!set || !canIn(set)} onclick={move('in')} data-tip="Zoom in">
				<span aria-hidden="true">+</span><span class="sr-only">Zoom in</span>
			</button>
			<button aria-disabled={!later} onclick={later ? move('later') : undefined} data-tip="Later">
				<Icon name="right" size={15} /><span class="sr-only">Later</span>
			</button>
		</div>
		<span class="time">
			{now ? period(now.from, now.to) : ''}{#if focus.view.part}&nbsp;<button
					class="icon-button"
					onclick={() => focus.zoom(null)}
				>
					<span aria-hidden="true">×</span><span class="sr-only">Whole period</span>
				</button>{/if}
		</span>
		<p class={['note', { old: part.isPlaceholderData }]}>
			{#if info}
				{#if hasFlows(info.newest)}<span>{points(info.step ?? 60)}</span>{/if}
				<span class="age">{briefAge(info, age)}</span>
				<a href={focus.href('/quality')}><i class={mark}></i>{share}</a>
			{:else if part.error}<span>The age and the coverage are not known</span>{/if}
		</p>
		<div class="share">
			<ShareButton exact={times} />
		</div>
	</div>
	{#if series && slid}
		<TimeSlider
			{series}
			end={slid.to}
			part={focus.view.part ?? slid}
			onmove={(p) => known && focus.zoom(p.from <= slid.from && p.to >= slid.to ? null : p)}
		/>
	{:else}<div class="wait"></div>{/if}
</section>

<style>
	.bar {
		padding: 14px var(--edge) 8px;
		border-bottom: 1px solid var(--border);
		background: var(--page);
	}
	.row {
		display: flex;
		align-items: center;
		gap: 8px;
	}
	.row:first-child {
		align-items: start;
	}
	.two {
		flex-wrap: wrap;
		margin: 8px 0 12px;
	}
	.picks {
		display: flex;
		padding-top: 2px;
	}
	.move button {
		min-width: max(30px, var(--touch));
		padding: 0;
	}
	.time {
		min-height: 20px;
		margin-left: 4px;
		font-size: 13px;
		font-weight: 600;
		font-variant-numeric: tabular-nums;
		white-space: nowrap;
	}
	.time button {
		display: inline-grid;
	}
	.note {
		display: flex;
		gap: 14px;
		min-height: 20px;
		margin: 0 4px 0 auto;
		color: var(--ink-muted);
		font-size: 12.5px;
		white-space: nowrap;
	}
	.note.old {
		opacity: 0.55;
	}
	/* Nothing moves while the age grows. */
	.age {
		min-width: 66px;
	}
	.note a {
		color: var(--ink-secondary);
		text-decoration: none;
	}
	.note a:hover {
		text-decoration: underline;
	}
	.note i {
		display: inline-block;
		width: 12px;
		height: 4px;
		margin-right: 6px;
		vertical-align: 2.5px;
		background: var(--ink-good);
	}
	.note .some {
		background: linear-gradient(90deg, var(--ink-good) 0 60%, var(--status-warning) 60%);
	}
	.note .none {
		background: var(--edge-error);
	}
	.wait {
		height: 56px;
	}
	.fold {
		display: none;
	}
	@media (max-width: 1400px) {
		.note {
			order: 3;
			width: 100%;
			margin: 0;
		}
		.share {
			margin-left: auto;
		}
	}
	@media (max-width: 1240px) {
		.bar:not(.open) .picks {
			display: none;
		}
		.fold {
			display: inline-flex;
			height: max(36px, var(--touch));
			font-size: 14px;
		}
		/* The pickers open below the search, and the button stays where it was pressed. */
		.open .row:first-child {
			display: grid;
			grid-template-columns: minmax(0, 1fr) auto;
		}
		.picks {
			flex-wrap: wrap;
			grid-column: 1 / -1;
		}
	}
	@media (max-width: 760px) {
		.bar {
			padding-top: 10px;
		}
		.bar:not(.open) :is(.two > .seg, .started) {
			display: none;
		}
		.two {
			gap: 6px 8px;
		}
		.when {
			flex: 1;
		}
		.share {
			order: 1;
		}
		.time {
			order: 2;
			width: 100%;
			margin: 0;
		}
		.note {
			flex-wrap: wrap;
			gap: 0 14px;
		}
	}
</style>
