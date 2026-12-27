<script lang="ts">
	/** The whole period: a usual one that follows the clock, or two exact times in the zone of flo. */
	import { focus } from '../state/focus.svelte.ts';
	import { remember } from '../state/period.ts';
	import { exact, sameTime, USUAL, type Part, type TimeRange } from '../state/terms.ts';
	import { fromInput, toInput, zoneName } from '../time.ts';
	import { PERIODS, periodName } from './periods.ts';
	import Pop from './Pop.svelte';

	/** The times on show: the form begins with them. */
	let { now }: { now: Part | null } = $props();
	let from = $state('');
	let to = $state('');
	let bad = $state('');
	let open = $state(false);
	/** Once for each opening: new data moves `now`, and must not take away what a person types. */
	let filled = false;
	$effect(() => {
		if (!open) filled = false;
		if (!open || filled || !now) return;
		filled = true;
		from = toInput(now.from);
		to = toInput(now.to);
		bad = '';
	});
	const text = $derived(periodName(focus.view.whole));

	function choose(time: TimeRange): void {
		focus.setWhole(time);
		remember(time);
	}
	function reset(): void {
		choose(USUAL);
		window.theme.choose('system');
	}
	function show(close: () => void): void {
		const [a, b] = [fromInput(from), fromInput(to)];
		if (a === null || b === null) bad = 'Give both times.';
		else if (b <= a) bad = 'The end is before the start.';
		else {
			focus.setWhole(exact({ from: a, to: b }));
			close();
		}
	}
</script>

<Pop {text} bind:open>
	{#snippet children(close)}
		{#each PERIODS as p (p.name)}
			<button
				class="item"
				aria-pressed={sameTime(p.time, focus.view.whole)}
				onclick={() => (choose(p.time), close())}
			>
				{p.name}
			</button>
		{/each}
		<hr />
		<form
			onsubmit={(e) => {
				e.preventDefault();
				show(close);
			}}
		>
			<label>From<input type="datetime-local" bind:value={from} /></label>
			<label>To<input type="datetime-local" bind:value={to} /></label>
			{#if bad}<p class="bad" role="alert">{bad}</p>{/if}
			<p>Times in {zoneName().replace('_', ' ')}</p>
			<button class="control">Show this period</button>
		</form>
		<hr />
		<button class="item" onclick={() => (reset(), close())}>Reset period and theme</button>
		<p class="note">This browser remembers both, but no exact times.</p>
	{/snippet}
</Pop>

<style>
	form {
		display: grid;
		gap: 8px;
		padding: 4px 10px 8px;
	}
	label {
		display: grid;
		gap: 2px;
		font-size: 12px;
		color: var(--ink-secondary);
	}
	input {
		height: max(32px, var(--touch));
		padding: 0 8px;
		border: 1px solid var(--edge-control);
		border-radius: 5px;
		background: var(--surface);
		color: var(--ink);
		font-size: 13.5px;
	}
	p {
		margin: 0;
		font-size: 12px;
		color: var(--ink-muted);
	}
	.note {
		padding: 0 10px 6px;
	}
	.bad {
		color: var(--ink-error);
	}
	.control {
		justify-content: center;
	}
</style>
