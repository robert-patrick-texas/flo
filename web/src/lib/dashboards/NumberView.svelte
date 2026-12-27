<script lang="ts">
	/** One large number, with the shape of the period behind its words. */
	import type { Answer } from '../ask/ask.ts';
	import SmallLine from '../charts/SmallLine.svelte';
	import type { LookId } from './looks.ts';
	import { numberOf } from './number.ts';

	let { answer, look }: { answer: Answer; look: LookId } = $props();
	const n = $derived(numberOf(look, answer));
	const unit = $derived(/^([\d.,<]+)(?:\s(.*))?$/.exec(n.text));
	let width = $state(0);
</script>

<div class="number" bind:clientWidth={width}>
	<p class={['big', { none: !n.known }]}>
		{#if unit}{unit[1]}{#if unit[2]}<small>&nbsp;{unit[2]}</small>{/if}{:else}{n.text}{/if}
	</p>
	{#if n.line && width > 220}
		<span class="line">
			<SmallLine values={n.line} width={Math.min(120, width * 0.36)} height={34} />
		</span>
	{/if}
	{#if n.change}
		<p class={{ unsure: n.change.unsure && !n.change.slight }}>
			{n.change.text}{#if n.change.unsure}<span title={n.change.unsure}>
					<span aria-hidden="true">&nbsp;▲</span> Not sure<span class="sr-only">
						: {n.change.unsure}
					</span>
				</span>{/if}
		</p>
	{/if}
	{#each n.below as line (line)}<p title={line}>{line}</p>{/each}
</div>

<style>
	.number {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto;
		align-content: start;
		align-items: center;
		gap: 0 12px;
	}
	p {
		grid-column: 1 / -1;
		margin: 0;
		overflow: hidden;
		color: var(--ink-secondary);
		font-size: 12.5px;
		line-height: 18px;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.big {
		grid-column: 1;
		color: var(--ink);
		font-size: 32px;
		font-weight: 700;
		font-variant-numeric: tabular-nums;
		letter-spacing: -0.02em;
		line-height: 36px;
	}
	.big small {
		color: var(--ink-muted);
		font-size: 17px;
		font-weight: 400;
		letter-spacing: 0;
	}
	.none {
		color: var(--ink-muted);
		font-size: 22px;
		font-weight: 400;
	}
	.line {
		grid-column: 2;
		grid-row: 1;
	}
	.unsure {
		color: var(--ink-warning);
	}
</style>
