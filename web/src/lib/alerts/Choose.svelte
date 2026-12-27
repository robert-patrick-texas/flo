<script lang="ts">
	/** Some of the circuits, routers or ranges, or all of them. Type to find, and tick each one. */
	import { createQuery } from '@tanstack/svelte-query';
	import { answer, api } from '../api/client.ts';
	import { count, plural } from '../format.ts';
	import Icon from '../frame/Icon.svelte';
	import { nameOf as known, need } from '../state/names.svelte.ts';
	import type { Thing } from './rules.ts';

	interface Props {
		label: string;
		of: 'circuits' | 'routers' | 'ranges';
		chosen: Thing[];
		error?: string | undefined;
	}
	let { label, of, chosen = $bindable(), error }: Props = $props();
	const id = $props.id();
	const WORDS = { circuits: 'circuit', routers: 'router', ranges: 'range' } as const;
	/** So many rows can be looked through. Beyond them, typing finds the rest. */
	const LIMIT = 30;
	let find = $state('');
	let open = $state(chosen.length > 0);

	interface Offer extends Thing {
		detail: string;
	}
	async function load(
		text: string,
		signal: AbortSignal
	): Promise<{ items: Offer[]; total: number }> {
		const query = { limit: LIMIT, ...(text === '' ? {} : { find: text }) };
		const ask = { params: { query }, signal };
		if (of === 'circuits') {
			const page = await answer(api.GET('/circuits', ask));
			const items = page.items.map((c) => ({
				id: String(c.id),
				name: c.name,
				detail: [c.router?.name, c.interface?.name].filter(Boolean).join(' ')
			}));
			return { items, total: page.total };
		}
		if (of === 'routers') {
			const page = await answer(api.GET('/routers', ask));
			return {
				items: page.items.map((r) => ({
					id: String(r.id),
					name: r.name,
					detail: r.site?.name ?? ''
				})),
				total: page.total
			};
		}
		const page = await answer(api.GET('/watch-ranges', ask));
		return {
			items: page.items.map((w) => ({
				id: String(w.id),
				name: w.prefix,
				detail: `${w.class}: ${w.reason}`
			})),
			total: page.total
		};
	}
	const list = createQuery(() => ({
		queryKey: ['choose', of, find.trim()],
		enabled: open,
		queryFn: ({ signal }: { signal: AbortSignal }) => load(find.trim(), signal)
	}));
	const offers = $derived(list.data?.items ?? []);
	const more = $derived((list.data?.total ?? 0) - offers.length);
	const has = (t: Thing): boolean => chosen.some((c) => c.id === t.id);
	/** A rule holds numbers. The names of circuits and routers are asked for, and those of ranges come with the list. */
	$effect(() => {
		if (of !== 'ranges')
			need(chosen.filter((c) => !c.name).map((c) => ({ field: WORDS[of], values: [c.id] })));
	});
	const nameOf = (t: Thing): string =>
		t.name || (offers.find((o) => o.id === t.id)?.name ?? known(WORDS[of], t.id));
	function toggle(o: Offer): void {
		chosen = has(o) ? chosen.filter((c) => c.id !== o.id) : [...chosen, { id: o.id, name: o.name }];
	}
</script>

<fieldset>
	<legend>{label}</legend>
	<div class="seg small" role="group" aria-label={label}>
		<button type="button" aria-pressed={!open} onclick={() => ((open = false), (chosen = []))}>
			All
		</button>
		<button type="button" aria-pressed={open} onclick={() => (open = true)}>
			Chosen{chosen.length > 0 ? `: ${count(chosen.length)}` : ''}
		</button>
	</div>
	{#if open}
		{#if chosen.length > 0}
			<ul class="chips" aria-label="Chosen">
				{#each chosen as c (c.id)}
					<li>
						<button
							type="button"
							class="control"
							onclick={() => (chosen = chosen.filter((x) => x.id !== c.id))}
						>
							{nameOf(c)}<Icon name="close" size={12} /><span class="sr-only">, remove</span>
						</button>
					</li>
				{/each}
			</ul>
		{:else}<p>Nothing is chosen yet, so the rule is about all of them.</p>{/if}
		<input
			type="search"
			placeholder="Find"
			aria-label="Find a {WORDS[of]}"
			bind:value={find}
			aria-controls="{id}-list"
		/>
		<div class="list" id="{id}-list">
			{#if list.error}<p class="error" role="alert">{list.error.message}</p>
			{:else if !list.data}<p>Loading</p>
			{:else}
				{#each offers as o (o.id)}
					<label>
						<input type="checkbox" checked={has(o)} onchange={() => toggle(o)} />
						<span>{o.name}</span><small>{o.detail}</small>
					</label>
				{:else}<p>Nothing matches.</p>{/each}
				{#if more > 0}<p>{plural(more, 'more')} match. Type more of the name.</p>{/if}
			{/if}
		</div>
	{/if}
	{#if error}<p class="error"><span aria-hidden="true">▲</span> {error}</p>{/if}
</fieldset>

<style>
	fieldset {
		display: grid;
		gap: 8px;
		min-width: 0;
		margin: 0;
		padding: 0;
		border: 0;
	}
	legend {
		margin-bottom: 5px;
		font-size: 13px;
		font-weight: 600;
	}
	.seg {
		justify-self: start;
	}
	.chips {
		display: flex;
		flex-wrap: wrap;
		gap: 6px;
		margin: 0;
		padding: 0;
		list-style: none;
	}
	input[type='search'] {
		width: 100%;
		min-height: max(34px, var(--touch));
		padding: 4px 10px;
		border: 1px solid var(--edge-control);
		border-radius: var(--corner);
		background: var(--surface);
		color: var(--ink);
	}
	.list {
		max-height: 184px;
		overflow: auto;
		border: 1px solid var(--border);
		border-radius: var(--corner);
	}
	.list p {
		padding: 8px 10px;
	}
	label {
		display: grid;
		grid-template-columns: auto auto minmax(0, 1fr);
		align-items: center;
		gap: 8px;
		min-height: max(30px, var(--touch));
		padding: 2px 10px;
	}
	label:hover {
		background: var(--tint);
	}
	small {
		overflow: hidden;
		color: var(--ink-muted);
		font-size: 12.5px;
		text-align: right;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	p {
		margin: 0;
		color: var(--ink-secondary);
		font-size: 12.5px;
	}
	.error {
		color: var(--ink-error);
	}
</style>
