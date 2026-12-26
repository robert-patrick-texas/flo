<script lang="ts">
	/** A yes or no of a form. */
	interface Props {
		label: string;
		checked?: boolean;
		help?: string;
		disabled?: boolean;
	}
	let { label, checked = $bindable(false), help, disabled = false }: Props = $props();
	const id = $props.id();
</script>

<div class="check">
	<input
		type="checkbox"
		{id}
		bind:checked
		{disabled}
		aria-describedby={help ? `${id}-help` : undefined}
	/>
	<label for={id}>{label}</label>
	{#if help}<p id="{id}-help">{help}</p>{/if}
</div>

<style>
	.check {
		display: grid;
		grid-template-columns: auto 1fr;
		gap: 2px 9px;
		align-items: center;
		min-height: var(--touch);
	}
	input {
		width: 17px;
		height: 17px;
		margin: 0;
	}
	p {
		grid-column: 2;
		margin: 0;
		color: var(--ink-secondary);
		font-size: 12.5px;
		line-height: 18px;
	}
</style>
