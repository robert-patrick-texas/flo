<script lang="ts">
	/** One end of the path: a site, a data center, or all that is outside. A host comes from the search box. */
	import { createQuery } from '@tanstack/svelte-query';
	import { answer, api } from '#lib/api/client.ts';
	import { count } from '#lib/format.ts';
	import type { Option } from '#lib/frame/pickers.ts';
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
	const LIMIT = 50;
	const id = $props.id();
	let open = $state(false);
	let find = $state('');
	let at = $state(0);
	/** Enter was pressed before the list of what is typed was here. This then closes the panel. */
	let early = $state<() => void>();
	const list = createQuery(() => ({
		queryKey: ['pick', 'end', find.trim()],
		enabled: open,
		queryFn: ({ signal }: { signal: AbortSignal }) => {
			const query = { limit: LIMIT, ...(find.trim() === '' ? {} : { find: find.trim() }) };
			return answer(api.GET('/sites', { params: { query }, signal }));
		}
	}));
	const options = $derived([
		...(OUTSIDE.name.toLowerCase().startsWith(find.trim().toLowerCase()) ? [OUTSIDE] : []),
		...(list.data?.items ?? []).map((x) => ({ id: String(x.id), name: x.code, detail: x.name }))
	]);
	const more = $derived((list.data?.total ?? 0) - (list.data?.items.length ?? 0));
	/** Until then the rows are those of the text before. */
	const ready = $derived(list.data !== undefined && !list.isPlaceholderData);

	function choose(o: Option | undefined, close: () => void): void {
		if (!o) return;
		close();
		find = '';
		at = 0;
		onchoose(o);
	}
	$effect(() => {
		if (!early || (open && !ready)) return;
		if (open) choose(options[0], early);
		early = undefined;
	});
	function key(e: KeyboardEvent, close: () => void): void {
		const by = { ArrowDown: 1, ArrowUp: -1 }[e.key];
		if (by === undefined && e.key !== 'Enter') return;
		if (!ready) early = e.key === 'Enter' ? close : early;
		else if (by === undefined) choose(options[at], close);
		else at = Math.max(0, Math.min(options.length - 1, at + by));
		e.preventDefault();
		document.getElementById(`${id}-${at}`)?.scrollIntoView({ block: 'nearest' });
	}
</script>

<Pop text="{name}: {value ?? 'choose'}" bind:open>
	{#snippet children(close)}
		<div class="ends">
			<input
				type="text"
				role="combobox"
				placeholder="Find a site"
				aria-label="{name}: find a site"
				aria-expanded="true"
				aria-controls="{id}-list"
				aria-autocomplete="list"
				aria-activedescendant={options.length > 0 ? `${id}-${at}` : undefined}
				autocomplete="off"
				spellcheck="false"
				maxlength="200"
				bind:value={find}
				oninput={() => ((at = 0), (early = undefined))}
				onkeydown={(e) => key(e, close)}
			/>
			{#if list.error}<p role="alert">{list.error.message}</p>{/if}
			<ul id="{id}-list" role="listbox" aria-label={name}>
				{#each options as o, i (o.id)}
					<!-- The input has the focus and takes the keys. -->
					<!-- svelte-ignore a11y_click_events_have_key_events -->
					<li
						id="{id}-{i}"
						role="option"
						class={{ at: i === at }}
						aria-selected={i === at}
						onpointerdown={(e) => e.preventDefault()}
						onclick={() => choose(o, close)}
					>
						{o.name}{#if o.detail}<small>{o.detail}</small>{/if}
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
		font-size: 13px;
	}
	li {
		display: flex;
		align-items: center;
		gap: 6px;
		min-height: max(28px, var(--touch));
		padding: 3px 8px;
		overflow: hidden;
		border-radius: 4px;
		cursor: pointer;
		white-space: nowrap;
	}
	li:hover {
		background: var(--surface-alt);
	}
	li.at {
		background: var(--tint);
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
