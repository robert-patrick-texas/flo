<script lang="ts">
	/** What a change would do, before anybody saves it. */
	import type { Schema } from '../api/client.ts';
	import Check from '../forms/Check.svelte';
	import { plural, percent, words } from '../format.ts';
	import type { Difference } from './facts.ts';
	import Differences from './Differences.svelte';
	import Refs from './Refs.svelte';

	interface Props {
		effect: Schema['Effect'];
		differs?: readonly Difference[];
		/** The second yes, where the change needs one. */
		approved?: boolean;
	}
	let { effect, differs = [], approved = $bindable(false) }: Props = $props();
	const touched = $derived(
		effect.bytes_day === null
			? 'not known'
			: words(effect.bytes_day, 'bytes') +
					(effect.share_day === null ? '' : `, ${percent(effect.share_day)} of all`)
	);
</script>

<section class="effect" aria-label="What it does">
	<div role="status">
		<h3>What it does</h3>
		<p>{effect.summary}</p>
	</div>
	<Differences {differs} />
	<dl>
		<dt>Traffic of the past day that it touches</dt>
		<dd>{touched}</dd>
	</dl>
	{#if effect.records_changed}
		<p>
			{plural(effect.records_changed, 'stored record')} would be counted or named in another way.
		</p>
	{/if}
	{#if effect.used_by.length > 0}<p>Used by <Refs refs={effect.used_by} />.</p>{/if}
	{#if effect.warnings.length > 0}
		<ul>
			{#each effect.warnings as warning, i (i)}
				<li><span aria-hidden="true">●&nbsp;</span>{warning}</li>
			{/each}
		</ul>
	{/if}
	{#if effect.needs_approval}
		<Check label="Yes, do it" help={effect.needs_approval} bind:checked={approved} />
	{/if}
</section>

<style>
	.effect {
		display: grid;
		gap: 10px;
		padding: 12px 14px;
		border: 1px solid var(--border);
		border-radius: var(--corner);
		background: var(--tint);
	}
	h3 {
		margin: 0 0 4px;
		font: 600 13px/18px var(--font-body);
		letter-spacing: 0;
	}
	p,
	dl,
	dd,
	ul {
		margin: 0;
	}
	dl {
		display: flex;
		flex-wrap: wrap;
		justify-content: space-between;
		gap: 0 12px;
		font-size: 13px;
	}
	dt {
		color: var(--ink-secondary);
	}
	dd {
		font-weight: 600;
		font-variant-numeric: tabular-nums;
	}
	ul {
		display: grid;
		gap: 4px;
		padding: 8px 10px;
		border: 1px solid var(--edge-attention);
		border-radius: var(--corner);
		background: var(--fill-attention);
		color: var(--ink-attention);
		list-style: none;
	}
</style>
