<script lang="ts">
	/** The list below the search box: what fits the typed word, or examples while nothing is typed. The box takes the keys. */
	import type { Schema } from '../api/client.ts';

	type Suggestion = Schema['Suggestion'];
	interface Props {
		/** Of the search box. */
		id: string;
		items: readonly Suggestion[];
		/** The one that the arrow keys are on. */
		at: number;
		typed: boolean;
		onchoose: (item: Suggestion) => void;
	}
	let { id, items, at, typed, onchoose }: Props = $props();
</script>

<ul
	id="{id}-list"
	class="t-popup"
	role="listbox"
	aria-label={typed ? 'Suggestions' : 'Examples'}
	hidden={items.length === 0}
>
	{#each items as s, i (i)}
		<!-- svelte-ignore a11y_click_events_have_key_events -->
		<li
			id="{id}-{i}"
			role="option"
			aria-selected={i === at}
			onpointerdown={(e) => e.preventDefault()}
			onclick={() => onchoose(s)}
		>
			{s.ref.name}{#if s.ref.detail}<small>{s.ref.detail}</small>{/if}<small class="kind">
				{typed ? s.ref.kind.replace('_', ' ') : s.text}
			</small>
		</li>
	{/each}
</ul>

<style>
	ul {
		position: absolute;
		z-index: 20;
		top: calc(100% + 4px);
		left: 0;
		width: min(520px, 100%);
		max-height: 340px;
		margin: 0;
		padding: 6px;
		overflow: auto;
		list-style: none;
		border: 1px solid var(--border);
		border-radius: min(var(--radius-small), 8px);
		background: var(--surface);
		box-shadow: var(--shadow);
		font-size: 13.5px;
	}
	li {
		display: flex;
		align-items: center;
		gap: 8px;
		min-height: max(30px, var(--touch));
		padding: 3px 8px;
		border-radius: 4px;
		cursor: pointer;
	}
	li:hover,
	li[aria-selected='true'] {
		background: var(--tint);
	}
	small {
		color: var(--ink-muted);
	}
	.kind {
		margin-left: auto;
	}
</style>
