<script lang="ts">
	/** Asks once more before something that cannot be undone here. */
	import type { Snippet } from 'svelte';
	import Buttons from '../forms/Buttons.svelte';
	import Dialog from '../forms/Dialog.svelte';
	import { Wrong } from '../forms/wrong.svelte.ts';

	interface Props {
		title: string;
		main: string;
		danger?: boolean;
		/** What it does. The window closes when it worked. */
		run: () => Promise<void> | void;
		onclose: () => void;
		children: Snippet;
		/** Other ways out, beside the main one. */
		more?: Snippet;
	}
	let { title, main, danger = false, run, onclose, children, more }: Props = $props();
	const wrong = new Wrong();
	async function go(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		if (await wrong.during(async () => run())) onclose();
	}
</script>

<Dialog {title} {onclose}>
	<form onsubmit={go}>
		<div class="text">{@render children()}</div>
		<Buttons {main} {danger} {wrong} working="One moment" oncancel={onclose}>
			{@render more?.()}
		</Buttons>
	</form>
</Dialog>

<style>
	form {
		display: grid;
		gap: 18px;
	}
	.text :global(p) {
		margin: 0 0 8px;
		color: var(--ink-secondary);
	}
</style>
