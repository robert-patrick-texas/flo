<script lang="ts">
	/** One end of the path: a site, a data center, or all that is outside. A host comes from the search box. */
	import { createQuery } from '@tanstack/svelte-query';
	import { count } from '#lib/format.ts';
	import { PICKERS, type Option } from '#lib/frame/pickers.ts';
	import Pop from '#lib/frame/Pop.svelte';

	interface Props {
		/** "From" */
		name: string;
		/** The end that is chosen now. */
		value: string | undefined;
		onchoose: (o: Option) => void;
	}
	let { name, value, onchoose }: Props = $props();
	const OUTSIDE: Option = { id: '1', name: 'Outside', detail: 'the Internet' };
	const lists = PICKERS.filter((p) => p.name === 'Site' || p.name === 'Data center');
	let open = $state(false);
	let find = $state('');
	const list = createQuery(() => ({
		queryKey: ['pick', 'end', find.trim()],
		enabled: open,
		queryFn: async ({ signal }: { signal: AbortSignal }) => {
			const pages = await Promise.all(lists.map((p) => p.load(find.trim(), signal)));
			return {
				options: pages.flatMap((p) => p.options),
				total: pages.reduce((n, p) => n + p.total, 0)
			};
		}
	}));
	const options = $derived([
		...(OUTSIDE.name.toLowerCase().startsWith(find.trim().toLowerCase()) ? [OUTSIDE] : []),
		...(list.data?.options ?? [])
	]);
	const more = $derived((list.data?.total ?? 0) - (list.data?.options.length ?? 0));
</script>

<Pop text="{name}: {value ?? 'choose'}" bind:open>
	{#snippet children(close)}
		<div class="ends">
			<input
				type="search"
				placeholder="Find a site"
				aria-label="{name}: find a site"
				maxlength="200"
				bind:value={find}
			/>
			{#if list.error}<p role="alert">{list.error.message}</p>{/if}
			<ul>
				{#each options as o (o.id)}
					<li>
						<button type="button" class="item" onclick={() => (close(), onchoose(o))}>
							{o.name}{#if o.detail}<small>{o.detail}</small>{/if}
						</button>
					</li>
				{/each}
			</ul>
			{#if list.data && options.length === 0}<p>Nothing has this name.</p>{/if}
			{#if more > 0}<p>{count(more)} more. Type a part of the name.</p>{/if}
		</div>
	{/snippet}
</Pop>

<style>
	.ends {
		width: min(300px, calc(100vw - 44px));
	}
	input {
		width: 100%;
		height: max(32px, var(--touch));
		padding: 0 10px;
		border: 1px solid var(--edge-control);
		border-radius: 5px;
		background: var(--surface);
		color: var(--ink);
	}
	ul {
		max-height: 300px;
		margin: 6px 0 0;
		padding: 0;
		overflow: auto;
		list-style: none;
	}
	small {
		overflow: hidden;
		color: var(--ink-muted);
		text-overflow: ellipsis;
	}
	p {
		margin: 8px 6px 4px;
		color: var(--ink-secondary);
		font-size: 12.5px;
	}
</style>
