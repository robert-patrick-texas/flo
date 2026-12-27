<script lang="ts">
	/** Some of many things, such as labels or sites: those chosen as chips, and a button with a list to search. */
	import Pop from '../frame/Pop.svelte';
	import Icon from '../frame/Icon.svelte';
	import type { Option } from './names.svelte.ts';

	export interface Section {
		/** "Labels" */
		name: string;
		/** undefined: the list is not here. */
		options: readonly Option[] | undefined;
		chosen: readonly number[];
		set: (ids: number[]) => void;
		/** The name of one that is chosen, also when the list does not have it. */
		of: (id: number) => string;
	}
	interface Props {
		label: string;
		sections: readonly Section[];
		help?: string;
		error?: string | undefined;
		/** What it means that nothing is chosen, on the button. */
		none?: string;
	}
	let { label, sections, help, error, none = 'Any' }: Props = $props();
	const id = $props.id();
	const SHOWN = 40;
	let find = $state('');
	let group: HTMLDivElement;
	const hits = $derived(
		sections.map((s) => {
			const text = find.trim().toLowerCase();
			const all = (s.options ?? []).filter((o) =>
				`${o.name} ${o.detail ?? ''}`.toLowerCase().includes(text)
			);
			return { s, all };
		})
	);
	const missing = $derived(sections.filter((s) => !s.options).map((s) => s.name));
	const several = $derived(sections.length > 1);
	const empty = $derived(sections.every((s) => s.chosen.length === 0));
	function toggle(s: Section, one: number): void {
		s.set(s.chosen.includes(one) ? s.chosen.filter((x) => x !== one) : [...s.chosen, one]);
	}
	/** The chip goes, so the focus goes to the button beside it. */
	function remove(s: Section, one: number): void {
		toggle(s, one);
		group.querySelector<HTMLElement>('.pop > button')?.focus();
	}
</script>

<div
	class="choose"
	role="group"
	aria-labelledby={id}
	aria-describedby={help || error ? `${id}-said` : undefined}
	data-invalid={error ? true : undefined}
	bind:this={group}
>
	<span class="label" {id}>{label}</span>
	<div class="chips">
		{#each sections as s (s.name)}
			{#each s.chosen as one (one)}
				<button type="button" class="chip" onclick={() => remove(s, one)}>
					{#if several}<small>{s.name}</small>{/if}
					{s.of(one)}<span class="sr-only">, remove</span><Icon name="close" size={13} />
				</button>
			{/each}
		{/each}
		<Pop text={empty ? none : 'Add'} label="Choose: {label}">
			<div class="list">
				<input
					type="search"
					aria-label="Find: {label}"
					placeholder="Find"
					autocomplete="off"
					bind:value={find}
				/>
				{#each hits as { s, all } (s.name)}
					{#if several && all.length > 0}<p>{s.name}</p>{/if}
					{#each all.slice(0, SHOWN) as o (o.id)}
						{const on = $derived(s.chosen.includes(o.id))}
						<button
							type="button"
							class="item"
							aria-pressed={on}
							aria-disabled={o.not !== undefined}
							onclick={() => !o.not && toggle(s, o.id)}
						>
							<span class="tick">
								{#if on}<Icon name="check" size={14} />{/if}
							</span>
							{o.name}
							{#if o.not ?? o.detail}<small>{o.not ?? o.detail}</small>{/if}
						</button>
					{/each}
					{#if all.length > SHOWN}<p>{all.length - SHOWN} more. Type a part of the name.</p>{/if}
				{/each}
				{#if missing.length > 0}<p>
						flo has not read {missing.length === 1 ? 'this list' : 'these lists'}: {missing.join(
							', '
						)}.
					</p>
				{:else if hits.every((h) => h.all.length === 0)}<p>
						{find.trim() === '' ? 'There is nothing to choose yet.' : 'Nothing has this name.'}
					</p>{/if}
			</div>
		</Pop>
	</div>
	{#if help || error}
		<p id="{id}-said" class={{ error }}>
			{#if error}<span aria-hidden="true">▲</span>&nbsp;{/if}{error ?? help}
		</p>
	{/if}
</div>

<style>
	.choose {
		display: grid;
		gap: 5px;
	}
	.label {
		font-size: 13px;
		font-weight: 600;
	}
	.chips {
		display: flex;
		flex-wrap: wrap;
		gap: 6px;
	}
	.chip {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		min-height: max(32px, var(--touch));
		max-width: 100%;
		padding: 2px 8px 2px 10px;
		border: 1px solid var(--border);
		border-radius: var(--corner);
		background: var(--tint);
		color: var(--ink);
		font-size: 13.5px;
		text-align: left;
		overflow-wrap: anywhere;
	}
	.chip:hover {
		border-color: var(--edge-control);
	}
	small,
	p {
		color: var(--ink-secondary);
		font-size: 12.5px;
	}
	p {
		margin: 0;
		line-height: 18px;
	}
	p.error {
		color: var(--ink-error);
	}
	.list {
		display: grid;
		width: min(320px, calc(100vw - 48px));
	}
	.list p {
		padding: 8px 10px 4px;
	}
	.list input {
		position: sticky;
		z-index: 1;
		top: 0;
		width: 100%;
		min-height: max(34px, var(--touch));
		margin-bottom: 4px;
		padding: 4px 10px;
		border: 1px solid var(--edge-control);
		border-radius: 5px;
		background: var(--surface);
		color: var(--ink);
	}
	.list .item {
		white-space: normal;
	}
	.list .item small {
		margin-left: auto;
		text-align: right;
	}
	.item[aria-disabled='true'] {
		color: var(--ink-muted);
	}
	.tick {
		display: grid;
		flex: 0 0 14px;
	}
</style>
