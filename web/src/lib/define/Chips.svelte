<script lang="ts">
	/** Several short values in a cell or beside a name. More than a few stay behind a button. */
	interface Props {
		items: readonly string[];
		/** For a list that is empty. */
		none?: string;
		most?: number;
		/** What they are, for the button: "ranges". */
		what?: string;
		plain?: boolean;
	}
	let { items, none = 'None', most = 3, what = 'more', plain = false }: Props = $props();
	let all = $state(false);
	const hidden = $derived(items.length - most);
</script>

{#if items.length === 0}<span class="none">{none}</span>{:else}
	<ul class={{ plain }}>
		{#each all || hidden === 1 ? items : items.slice(0, most) as text, i (i)}<li>{text}</li>{/each}
	</ul>
	{#if hidden > 1}
		<button type="button" class="quiet" aria-expanded={all} onclick={() => (all = !all)}>
			{all ? 'Fewer' : `${hidden} more`}<span class="sr-only">&nbsp;{what}</span>
		</button>
	{/if}
{/if}

<style>
	ul {
		display: flex;
		flex-wrap: wrap;
		gap: 4px;
		margin: 0;
		padding: 0;
		list-style: none;
	}
	li {
		max-width: 100%;
		padding: 1px 7px;
		border-radius: min(var(--radius-small), 5px);
		background: var(--tint);
		overflow-wrap: anywhere;
	}
	.plain {
		display: grid;
		gap: 0;
	}
	.plain li {
		padding: 0;
		background: none;
		font-variant-numeric: tabular-nums;
		white-space: nowrap;
	}
	.quiet {
		margin-left: -6px;
	}
	.none {
		color: var(--ink-muted);
	}
</style>
