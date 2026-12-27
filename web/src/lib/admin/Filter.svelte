<script lang="ts">
	/** One choice that narrows a list. It stands in the address of the page, so a link keeps it. */
	import { focus } from '../state/focus.svelte.ts';
	import type { Choice } from './words.ts';
	interface Props {
		label: string;
		/** Its name in the address. */
		name: string;
		/** The first one is the usual one, and is not in the address. */
		options: readonly Choice[];
	}
	let { label, name, options }: Props = $props();
	const id = $props.id();
	const now = $derived(focus.option(name) ?? options[0]?.value ?? '');
</script>

<div>
	<label for={id}>{label}</label>
	<select
		{id}
		value={now}
		onchange={(e) => {
			const { value } = e.currentTarget;
			focus.setOption(name, value === options[0]?.value ? null : value);
		}}
	>
		{#each options as o (o.value)}<option value={o.value}>{o.name}</option>{/each}
	</select>
</div>

<style>
	div {
		display: flex;
		align-items: center;
		gap: 6px;
		min-width: 0;
	}
	label {
		color: var(--ink-secondary);
		font-size: 13px;
	}
	select {
		min-width: 0;
		max-width: 260px;
		height: max(32px, var(--touch));
		padding: 0 6px;
		border: 1px solid var(--edge-control);
		border-radius: var(--corner);
		background: var(--surface);
		color: var(--ink);
		font-size: 13.5px;
	}
</style>
