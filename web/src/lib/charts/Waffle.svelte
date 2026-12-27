<script lang="ts">
	/** Shares of a whole: one square is 1%. Tone and pattern tell the kinds apart, never the color of an application. */
	import { percent, sum, words, type Measure } from '../format.ts';
	import { isOff } from './pick.ts';
	import { squares } from './squares.ts';

	interface Part {
		id: string;
		name: string;
		value: number | null;
	}
	interface Props {
		/** Four at most: more kinds cannot be told apart. */
		parts: readonly Part[];
		measure?: Measure;
		picked?: readonly string[];
		onpick?: (id: string, name: string) => void;
	}
	let { parts, measure = 'bits_per_second', picked = [], onpick }: Props = $props();
	const count = $derived(squares(parts.map((p) => p.value)));
	/** The squares are whole. The figure is not: 0% is a zero that was measured. */
	const all = $derived(sum(parts.map((p) => p.value)));
	const share = $derived((p: Part): string => (all ? percent((p.value ?? 0) / all) : ''));
	const cells = $derived((count ?? []).flatMap((n, k) => new Array<number>(n).fill(k)));
	const dim = $derived((k: number) => isOff(picked, parts[k]?.id ?? ''));
</script>

<div class="waffle">
	{#if count}
		<div
			class="squares"
			role="img"
			aria-label={parts.map((p) => `${p.name} ${share(p)}`).join(', ')}
		>
			{#each cells as k, i (i)}<i class={[`k${k}`, { off: dim(k) }]}></i>{/each}
		</div>
	{/if}
	<ul>
		{#each parts as p, k (p.id || p.name)}
			<li class={{ off: dim(k) }}>
				<i class="k{k}"></i>
				{#if onpick}<button
						aria-pressed={picked.includes(p.id)}
						onclick={() => onpick(p.id, p.name)}
					>
						{p.name}
					</button>{:else}<span>{p.name}</span>{/if}
				<b>{share(p)}</b>
				<small>{words(p.value, measure)}</small>
			</li>
		{/each}
	</ul>
</div>

<style>
	.waffle {
		display: flex;
		gap: 24px;
		align-items: center;
	}
	.squares {
		display: grid;
		grid-template: repeat(10, 12px) / repeat(10, 12px);
		gap: 3px;
		flex: none;
	}
	i {
		display: block;
		width: 12px;
		height: 12px;
		border-radius: 2px;
		--c: var(--flow-in);
		transition: opacity 160ms var(--ease);
	}
	.k0 {
		background: var(--c);
	}
	.k1 {
		background: var(--flow-out);
	}
	.k2 {
		background: radial-gradient(circle, var(--c) 0 2.6px, transparent 3px);
		box-shadow: inset 0 0 0 1.5px var(--c);
	}
	.k3 {
		box-shadow: inset 0 0 0 1.5px var(--c);
	}
	i.off,
	.off i {
		opacity: 0.3;
	}
	ul {
		list-style: none;
		margin: 0;
		padding: 0;
		flex: 1;
		font-size: 13px;
		min-width: 0;
		overflow-wrap: anywhere;
	}
	li {
		display: grid;
		grid-template-columns: 12px minmax(0, 1fr) auto;
		gap: 0 9px;
		align-items: center;
		padding: 5px 0;
	}
	/* Four of them still fit in the panel of a dashboard. */
	li:first-child:nth-last-child(4),
	li:first-child:nth-last-child(4) ~ li {
		padding: 1px 0;
	}
	li.off :is(b, span, button) {
		color: var(--ink-muted);
	}
	li + li {
		border-top: 1px solid var(--border);
	}
	button {
		justify-self: start;
		min-height: var(--touch);
		padding: 0;
		border: 0;
		background: none;
		color: var(--ink);
		text-align: left;
	}
	button:hover {
		text-decoration: underline;
	}
	button[aria-pressed='true'] {
		font-weight: 600;
	}
	b,
	small {
		font-variant-numeric: tabular-nums;
		text-align: right;
		font-weight: 600;
	}
	small {
		grid-column: 2 / -1;
		color: var(--ink-muted);
		font-weight: 400;
		text-align: left;
		font-size: 12px;
	}
</style>
