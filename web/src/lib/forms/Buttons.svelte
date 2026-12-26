<script lang="ts">
	/** The foot of a form: what is wrong, the one main button, and the way back. */
	import type { Snippet } from 'svelte';
	import type { Wrong } from './wrong.svelte.ts';
	interface Props {
		main: string;
		/** While the server works on it. */
		working?: string;
		wrong?: Wrong;
		oncancel?: () => void;
		danger?: boolean;
		disabled?: boolean;
		children?: Snippet;
	}
	let {
		main,
		working = 'Saving',
		wrong,
		oncancel,
		danger = false,
		disabled = false,
		children
	}: Props = $props();
</script>

{#if wrong?.rest}<p class="error" role="alert">
		<span aria-hidden="true">▲</span>
		{wrong.rest}
	</p>{/if}
<div class="buttons">
	<button class={['main', danger ? 't-danger' : 't-primary']} disabled={disabled || wrong?.busy}>
		{wrong?.busy ? working : main}
	</button>
	{#if oncancel}<button type="button" class="control" onclick={oncancel}>Cancel</button>{/if}
	{@render children?.()}
</div>

<style>
	.buttons {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
	}
	.main,
	.control {
		height: max(36px, var(--touch));
		padding: 0 16px;
	}
	.main {
		border: 0;
		border-radius: min(var(--radius-small), 7px);
		font-weight: 600;
	}
	.t-danger {
		border: 1px solid var(--edge-error);
		background: var(--surface);
	}
	.error {
		margin: 0;
		color: var(--ink-error);
	}
</style>
