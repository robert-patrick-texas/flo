<script lang="ts">
	/** A window with a form. Escape, a click beside it and its cross ask first when something typed would go. */
	import type { Snippet } from 'svelte';
	import Dialog from '../forms/Dialog.svelte';
	import Unsaved from './Unsaved.svelte';
	interface Props {
		title: string;
		/** Something was typed, and is not saved. */
		dirty: boolean;
		onclose: () => void;
		children: Snippet;
	}
	let { title, dirty, onclose, children }: Props = $props();
	let asking = $state(false);
	function ask(): void {
		if (dirty) asking = true;
		else onclose();
	}
	/** The browser lets a page hold a window open once, and closes it by the next Escape. So the key does not reach it. */
	function escape(e: KeyboardEvent): void {
		if (e.key !== 'Escape' || !dirty || asking) return;
		e.preventDefault();
		ask();
	}
</script>

<svelte:window onkeydowncapture={escape} />
<Dialog {title} onclose={ask}>{@render children()}</Dialog>
{#if asking}<Unsaved onstay={() => (asking = false)} onleave={onclose} />{/if}
