<script lang="ts">
	/** Which source wins where several say something else. CSV files and edits always come first (D-08). */
	import { api, type Schema } from '../api/client.ts';
	import { useGet } from '../ask/ask.ts';
	import Icon from '../frame/Icon.svelte';
	import Panel from '../frame/Panel.svelte';
	import Editor from './Editor.svelte';
	import { sourceName } from './sources.ts';

	type Lists = Pick<Schema['Ranking'], 'addresses' | 'routers' | 'published_servers'>;
	const LISTS: readonly [keyof Lists, string][] = [
		['addresses', 'Addresses, tags and classes'],
		['routers', 'Routers and sites'],
		['published_servers', 'Published servers']
	];
	const ranking = useGet(
		() => ['source-ranking'],
		(signal) => api.GET('/source-ranking', { signal })
	);
	/** The lists as a person moved them. null: as they are stored. */
	let moved = $state.raw<Lists | null>(null);
	/** The one that the moves began with: someone else can change the order in the meantime. */
	let revision = 0;
	let saving = $state(false);
	const now = $derived(moved ?? ranking.data);
	/** The first one never moves, and nothing moves above it. */
	const can = (i: number, by: -1 | 1, n: number): boolean => i > 0 && i + by > 0 && i + by < n;

	function move(list: keyof Lists, i: number, by: -1 | 1): void {
		if (!now || !can(i, by, now[list].length)) return;
		if (!moved) revision = ranking.data?.revision ?? 0;
		const all = [...now[list]];
		const [one] = all.splice(i, 1);
		if (one !== undefined) all.splice(i + by, 0, one);
		moved = {
			addresses: now.addresses,
			routers: now.routers,
			published_servers: now.published_servers,
			[list]: all
		};
	}
</script>

<Panel title="Which source wins" ask={ranking}>
	<div class="lists">
		{#each LISTS as [key, name] (key)}
			<section aria-label={name}>
				<h3>{name}</h3>
				<ol>
					{#each now?.[key] ?? [] as kind, i (kind)}
						{const n = $derived(now?.[key].length ?? 0)}
						<li>
							<span>{sourceName(kind)}</span>
							{#if i === 0}<small>always first</small>{:else}
								{#each [-1, 1] as const as by (by)}
									<button
										class={['icon-button', { up: by < 0 }]}
										aria-disabled={!can(i, by, n)}
										onclick={() => move(key, i, by)}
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
			</section>
		{/each}
	</div>
	<p>
		{#if moved}
			<button class="control" onclick={() => (saving = true)}>See what it changes</button>
			<button class="control bare" onclick={() => (moved = null)}>Undo</button>
		{:else}The highest one wins for each value. A smaller range still wins over a larger one.{/if}
	</p>
</Panel>
{#if saving && moved}
	{const body = $derived(moved)}
	<Editor
		title="Change which source wins"
		said="The new order is in force."
		onclose={() => (saving = false)}
		onsaved={() => (moved = null)}
		send={(dry_run) =>
			api.PUT('/source-ranking', {
				params: { query: { revision, dry_run } },
				body
			})}
	>
		<p>
			A new order can change the site and the organization of many ranges at once. First see how
			many.
		</p>
	</Editor>
{/if}

<style>
	.lists {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(min(240px, 100%), 1fr));
		gap: 16px 32px;
	}
	h3 {
		margin: 0 0 4px;
		color: var(--ink-secondary);
		font: 400 13px/20px var(--font-body);
		letter-spacing: 0;
	}
	ol {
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
