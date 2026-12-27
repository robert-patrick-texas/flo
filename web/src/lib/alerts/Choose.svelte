<script lang="ts">
	/** Some of the circuits, routers or ranges, or all of them. Type to find, and choose each one. */
	import { createQuery } from '@tanstack/svelte-query';
	import { answer, api } from '../api/client.ts';
	import { count } from '../format.ts';
	import FindList from '../frame/FindList.svelte';
	import Icon from '../frame/Icon.svelte';
	import type { Option, PickerOf } from '../frame/pickers.ts';
	import { nameOf as known, need } from '../state/names.svelte.ts';
	import type { Thing } from './rules.ts';

	interface Props {
		label: string;
		of: 'circuits' | 'routers' | 'ranges';
		chosen: Thing[];
		error?: string | undefined;
	}
	let { label, of, chosen = $bindable(), error }: Props = $props();
	/** So many rows can be looked through. Beyond them, typing finds the rest. */
	const LIMIT = 30;
	let find = $state('');
	let open = $state(chosen.length > 0);

	const ask = (text: string, signal: AbortSignal) => ({
		params: { query: { limit: LIMIT, ...(text === '' ? {} : { find: text }) } },
		signal
	});
	const LISTS: Record<Props['of'], { one: string; load: PickerOf['load'] }> = {
		circuits: {
			one: 'circuit',
			load: async (text, signal) => {
				const { items, total } = await answer(api.GET('/circuits', ask(text, signal)));
				const line = (c: (typeof items)[number]): string =>
					[c.router?.name, c.interface?.name].filter(Boolean).join(' ');
				const options = items.map((c) => ({ id: String(c.id), name: c.name, detail: line(c) }));
				return { options, total };
			}
		},
		routers: {
			one: 'router',
			load: async (text, signal) => {
				const { items, total } = await answer(api.GET('/routers', ask(text, signal)));
				const options = items.map((r) => ({
					id: String(r.id),
					name: r.name,
					detail: r.site?.name ?? ''
				}));
				return { options, total };
			}
		},
		ranges: {
			one: 'range',
			load: async (text, signal) => {
				const { items, total } = await answer(api.GET('/watch-ranges', ask(text, signal)));
				const options = items.map((w) => ({
					id: String(w.id),
					name: w.prefix,
					detail: `${w.class}: ${w.reason}`
				}));
				return { options, total };
			}
		}
	};
	const { one, load } = $derived(LISTS[of]);
	/** A rule holds numbers. The names of circuits and routers are asked for, and those of ranges come with the list. */
	const unnamed = $derived(chosen.filter((c) => !c.name).map((c) => c.id));
	$effect(() => {
		if (of !== 'ranges') need(unnamed.map((c) => ({ field: one, values: [c] })));
	});
	const ranges = createQuery(() => ({
		queryKey: ['pick', of, ''],
		enabled: of === 'ranges' && unnamed.length > 0,
		queryFn: ({ signal }: { signal: AbortSignal }) => load('', signal)
	}));
	const nameOf = (t: Thing): string =>
		t.name || (ranges.data?.options.find((o) => o.id === t.id)?.name ?? known(one, t.id));
	function toggle({ id, name }: Option): void {
		chosen = chosen.some((c) => c.id === id)
			? chosen.filter((c) => c.id !== id)
			: [...chosen, { id, name }];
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
			<ul aria-label="Chosen">
				{#each chosen as c (c.id)}
					<li>
						<button type="button" class="control" onclick={() => toggle({ ...c, name: nameOf(c) })}>
							{nameOf(c)}<Icon name="close" size={12} /><span class="sr-only">, remove</span>
						</button>
					</li>
				{/each}
			</ul>
		{:else}<p>Nothing is chosen yet, so the rule is about all of them.</p>{/if}
		<FindList
			{label}
			find="Find a {one}"
			key={of}
			{load}
			picked={chosen.map((c) => c.id)}
			onchoose={toggle}
			bind:text={find}
		/>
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
	ul {
		display: flex;
		flex-wrap: wrap;
		gap: 6px;
		margin: 0;
		padding: 0;
		list-style: none;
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
