<script lang="ts">
	/** What is wrong now, the worst first. */
	import type { Schema } from '../api/client.ts';
	import type { Asked } from '../ask/ask.ts';
	import { count } from '../format.ts';
	import Said from '../frame/Said.svelte';
	import { troubleOf } from '../frame/states.ts';
	import Waiting from '../frame/Waiting.svelte';
	import Card from './Card.svelte';

	interface Props {
		ask: Asked<Schema['AlertList']>;
		now: number;
		called: string | null;
		/** How many rules are on. undefined: not known yet. */
		rules: number | undefined;
	}
	let { ask, now, called, rules }: Props = $props();
	const worst = { critical: 0, warning: 1 };
	const list = $derived(
		(ask.data?.items ?? []).toSorted((a, b) => worst[a.severity] - worst[b.severity])
	);
</script>

<section aria-label="Open alerts" aria-busy={ask.isFetching}>
	{#if ask.error}
		<Said trouble={troubleOf(ask.error)} height={240} again={() => void ask.refetch()} />
	{:else if !ask.data}<Waiting height={240} />
	{:else if list.length === 0}
		<div class="t-panel calm">
			<Said
				nothing={rules === 0
					? 'No rule is on, so flo would not tell you when something breaks. Add one under Rules.'
					: 'Every rule was looked at, and none has a cause. New alerts show here by themselves.'}
				height={180}
			/>
		</div>
	{:else}
		{#each list as a (a.id)}
			<Card alert={a} {now} called={called === String(a.id)} onseen={() => void ask.refetch()} />
		{/each}
		{#if ask.data.total > list.length}
			<p>These are the newest {count(list.length)} of {count(ask.data.total)} open alerts.</p>
		{/if}
	{/if}
</section>

<style>
	section {
		display: grid;
		gap: 12px;
	}
	.calm {
		border-radius: min(var(--radius-small), 8px);
	}
	p {
		margin: 0;
		color: var(--ink-secondary);
	}
</style>
