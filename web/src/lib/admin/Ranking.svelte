<script lang="ts">
	/** Which source wins where several say something else of an address range. CSV files and edits always come first (D-08). */
	import { api } from '../api/client.ts';
	import { useGet } from '../ask/ask.ts';
	import Icon from '../frame/Icon.svelte';
	import Panel from '../frame/Panel.svelte';
	import Editor from './Editor.svelte';
	import { sourceName } from './sources.ts';

	const ranking = useGet(
		() => ['source-ranking'],
		(signal) => api.GET('/source-ranking', { signal })
	);
	/** The list as a person moved it. null: as it is stored. */
	let moved = $state.raw<string[] | null>(null);
	/** The one that the moves began with: someone else can change the order in the meantime. */
	let revision = 0;
	let saving = $state(false);
	const now = $derived(moved ?? ranking.data?.addresses ?? []);
	/** The first one never moves, and nothing moves above it. */
	const can = (i: number, by: -1 | 1): boolean => i > 0 && i + by > 0 && i + by < now.length;

	function move(i: number, by: -1 | 1): void {
		if (!can(i, by)) return;
		if (!moved) revision = ranking.data?.revision ?? 0;
		const all = [...now];
		const [one] = all.splice(i, 1);
		if (one !== undefined) all.splice(i + by, 0, one);
		moved = all;
	}
</script>

<Panel title="Which source wins" ask={ranking}>
	<ol aria-label="Sources of address ranges">
		{#each now as kind, i (kind)}
			<li>
				<span>{sourceName(kind)}</span>
				{#if i === 0}<small>always first</small>{:else}
					{#each [-1, 1] as const as by (by)}
						<button
							class={['icon-button', { up: by < 0 }]}
							aria-disabled={!can(i, by)}
							onclick={() => move(i, by)}
						>
							<Icon name="down" size={15} /><span class="sr-only">
								{by < 0 ? 'Up' : 'Down'}: {sourceName(kind)}
							</span>
						</button>
					{/each}
				{/if}
			</li>
		{/each}
	</ol>
	<p>
		{#if moved}
			<button class="control" onclick={() => (saving = true)}>See what it changes</button>
			<button class="control bare" onclick={() => (moved = null)}>Undo</button>
		{:else}The highest one wins for each value. A smaller range still wins over a larger one.{/if}
	</p>
</Panel>
{#if saving && moved}
	{const addresses = $derived(moved)}
	<Editor
		title="Change which source wins"
		said="The new order is in force."
		onclose={() => (saving = false)}
		onsaved={() => (moved = null)}
		send={(dry_run) =>
			api.PUT('/source-ranking', {
				params: { query: { revision, dry_run } },
				body: { addresses }
			})}
	>
		<p>
			A new order can change the site and the organization of many ranges at once. First see how
			many.
		</p>
	</Editor>
{/if}

<style>
	ol {
		max-width: 420px;
		margin: 0;
		padding: 0;
		counter-reset: place;
		list-style: none;
	}
	li {
		display: flex;
		align-items: center;
		gap: 4px;
		min-height: max(32px, var(--touch));
		border-bottom: 1px solid var(--border);
		counter-increment: place;
	}
	li::before {
		content: counter(place);
		width: 20px;
		color: var(--ink-muted);
		font-variant-numeric: tabular-nums;
	}
	li span:first-child {
		flex: 1;
	}
	.up :global(svg) {
		rotate: 180deg;
	}
	small,
	p {
		color: var(--ink-muted);
		font-size: 12.5px;
	}
	p {
		margin: 12px 0 0;
	}
</style>
