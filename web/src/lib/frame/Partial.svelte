<script lang="ts">
	/** Above the charts: which router was silent and when, and the notes of flo. Nothing at all when there is nothing to say. */
	import type { Schema } from '../api/client.ts';
	import { covered } from '../format.ts';
	import { focus } from '../state/focus.svelte.ts';
	import { session } from '../state/session.svelte.ts';
	import { missing, slight } from './states.ts';

	let { info }: { info: Schema['Info'] | undefined } = $props();
	const SHOWN = 2;
	const all = $derived(missing(info));
</script>

{#if info && (all.length > 0 || info.coverage.status !== 'complete')}
	{const whole = $derived(info.coverage.status === 'complete')}
	{const little = $derived(slight(info))}
	<div class={['partial banner', { 't-attention': !little }]} role="status">
		<p>
			{#if !whole}<b>
					<span aria-hidden="true">●&nbsp;</span>
					{covered(info.coverage)}.
				</b>{/if}
			{all.slice(0, SHOWN).join(' ')}
		</p>
		{#if all.length > SHOWN}
			<details>
				<summary>{all.length - SHOWN} more</summary>
				<ul>
					{#each all.slice(SHOWN) as line, i (i)}<li>{line}</li>{/each}
				</ul>
			</details>
		{/if}
		{#if info.coverage.status === 'none' && session.may('admin')}
			<a href={focus.href('/admin/interfaces')}>Roles of the interfaces</a>
		{/if}
		<a href={focus.href('/quality')}>Data quality</a>
	</div>
{/if}

<style>
	.partial {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		gap: 4px 16px;
	}
	p {
		flex: 1 1 320px;
		margin: 0;
	}
	ul {
		margin: 6px 0;
		padding-left: 18px;
	}
	summary {
		cursor: pointer;
	}
	a {
		color: inherit;
		font-weight: 600;
	}
</style>
