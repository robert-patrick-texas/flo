<script lang="ts">
	/** The color of an application in every chart. Two applications never share one. */
	import type { Schema } from '../api/client.ts';
	import { fill } from '../charts/series.ts';
	interface Props {
		value: number;
		categories: readonly Schema['Category'][];
		/** The one that is open. */
		own?: number | undefined;
		error?: string | undefined;
	}
	let { value = $bindable(), categories, own, error }: Props = $props();
	const name = $props.id();
	const SLOTS = [1, 2, 3, 4, 5, 6, 7, 8];
	const user = $derived((slot: number) => categories.find((c) => c.slot === slot && c.id !== own));
</script>

<fieldset aria-describedby="{name}-said">
	<legend>Color</legend>
	<div>
		<label class="none">
			<input type="radio" {name} value={0} bind:group={value} />None
		</label>
		{#each SLOTS as slot (slot)}
			{const by = $derived(user(slot))}
			<label class={{ taken: by }} title={by ? `Used by ${by.name}` : `Color ${slot}`}>
				<input type="radio" {name} value={slot} disabled={by !== undefined} bind:group={value} />
				<i style:background={fill(slot)}></i>
				<span class="sr-only">Color {slot}{by ? `, used by ${by.name}` : ''}</span>
			</label>
		{/each}
	</div>
	<p id="{name}-said" class={{ error }}>
		{error ??
			'Without a color it is a part of Other in charts. A crossed one belongs to another application.'}
	</p>
</fieldset>

<style>
	fieldset {
		margin: 0;
		padding: 0;
		border: 0;
	}
	legend {
		margin-bottom: 5px;
		padding: 0;
		font-size: 13px;
		font-weight: 600;
	}
	div {
		display: flex;
		flex-wrap: wrap;
		gap: 6px;
	}
	label {
		position: relative;
		display: inline-flex;
		align-items: center;
		gap: 5px;
		min-height: max(30px, var(--touch));
		padding: 0 8px;
		border: 1px solid var(--border);
		border-radius: var(--corner);
		font-size: 13px;
	}
	label:has(:checked) {
		border-color: var(--ink);
		background: var(--tint);
	}
	input {
		margin: 0;
	}
	i {
		width: 16px;
		height: 16px;
		border-radius: 4px;
	}
	.taken i {
		opacity: 0.45;
	}
	.taken::after {
		position: absolute;
		inset: 50% 4px auto;
		border-top: 2px solid var(--ink-secondary);
		transform: rotate(-24deg);
		content: '';
	}
	p {
		margin: 5px 0 0;
		color: var(--ink-secondary);
		font-size: 12.5px;
		line-height: 18px;
	}
	.error {
		color: var(--ink-error);
	}
</style>
