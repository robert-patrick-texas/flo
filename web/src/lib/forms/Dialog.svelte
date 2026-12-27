<script lang="ts">
	/** A window over the page. Escape closes it, and the focus goes back to where it was. */
	import type { Snippet } from 'svelte';
	import Icon from '../frame/Icon.svelte';
	interface Props {
		title: string;
		onclose: () => void;
		children: Snippet;
		/** The buttons at its foot. */
		foot?: Snippet;
	}
	let { title, onclose, children, foot }: Props = $props();
	const id = $props.id();
	/** The press began on the backdrop. One that selects text can end there. */
	let outside = false;
	function open(node: HTMLDialogElement): () => void {
		const before = document.activeElement;
		node.showModal();
		return () => {
			if (before instanceof HTMLElement && before.isConnected) before.focus();
		};
	}
</script>

<dialog
	{@attach open}
	aria-labelledby={id}
	oncancel={(e) => {
		e.preventDefault();
		onclose();
	}}
	onpointerdown={(e) => (outside = e.target === e.currentTarget)}
	onclick={(e) => outside && e.target === e.currentTarget && onclose()}
>
	<div class="inside">
		<header>
			<h2 {id}>{title}</h2>
			<button class="icon-button" onclick={onclose}>
				<Icon name="close" /><span class="sr-only">Close</span>
			</button>
		</header>
		{@render children()}
		{#if foot}<footer>{@render foot()}</footer>{/if}
	</div>
</dialog>

<style>
	dialog {
		width: min(560px, calc(100vw - 28px));
		max-height: calc(100vh - 48px);
		padding: 0;
		border: 1px solid var(--border);
		border-radius: min(var(--radius-small), 10px);
		background: var(--surface);
		color: var(--ink);
	}
	.inside {
		padding: 16px 20px 20px;
	}
	header {
		display: flex;
		align-items: start;
		justify-content: space-between;
		gap: 12px;
		margin-bottom: 12px;
	}
	h2 {
		margin: 4px 0 0;
		font: 600 17px/22px var(--font-body);
		letter-spacing: 0;
	}
	footer {
		display: flex;
		justify-content: end;
		gap: 8px;
		margin-top: 20px;
	}
</style>
