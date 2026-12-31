<script lang="ts">
	/** The head of a group with its servers below it, when it is open. */
	import type { Snippet } from 'svelte';
	import Icon from '#lib/frame/Icon.svelte';
	interface Props {
		name: string;
		detail: string;
		size: string;
		open: boolean;
		onturn: () => void;
		children: Snippet;
	}
	let { name, detail, size, open, onturn, children }: Props = $props();
</script>

<section>
	<h3>
		<button aria-expanded={open} onclick={onturn}>
			<span class={['turn', { open }]}><Icon name="right" size={13} /></span>
			<span>
				<b>{name}</b>
				{detail}{#if size}<small>&ensp;{size}</small>{/if}
			</span>
		</button>
	</h3>
	{#if open}{@render children()}{/if}
</section>

<style>
	h3 {
		margin: 0;
		font: 400 13.5px/20px var(--font-body);
		letter-spacing: 0;
	}
	button {
		display: flex;
		align-items: center;
		gap: 6px;
		width: 100%;
		min-height: max(38px, var(--touch));
		padding: 6px 8px;
		border: 0;
		border-bottom: 1px solid var(--border);
		border-radius: 0;
		background: var(--surface-alt);
		color: var(--ink);
		text-align: left;
	}
	b {
		font-weight: 600;
	}
	small {
		color: var(--ink-secondary);
		font-size: 13px;
	}
	.turn {
		display: inline-grid;
		color: var(--ink-muted);
	}
	.turn.open {
		transform: rotate(90deg);
	}
</style>
