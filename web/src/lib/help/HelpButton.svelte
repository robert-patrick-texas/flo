<script lang="ts">
	/** Opens and closes the help of the page. The key ? does the same, but not while somebody types. */
	import QuestionMark from './QuestionMark.svelte';

	let { open, ontoggle }: { open: boolean; ontoggle: () => void } = $props();
	let button: HTMLButtonElement;
	export const focus = (): void => button.focus();

	function key(e: KeyboardEvent): void {
		if (e.key !== '?' || e.ctrlKey || e.metaKey || e.altKey) return;
		const typing = (e.target as Element).closest?.('input, textarea, select, [contenteditable]');
		// A form over the page has to be closed first.
		if (typing || (!open && document.querySelector('dialog:modal'))) return;
		e.preventDefault();
		ontoggle();
	}
</script>

<svelte:window onkeydown={key} />
<button
	type="button"
	class="icon"
	aria-haspopup="dialog"
	aria-expanded={open}
	bind:this={button}
	onclick={ontoggle}
>
	<QuestionMark /><span class="word">Help</span>
</button>

<style>
	button {
		grid-auto-flow: column;
		gap: 6px;
		font-size: 13.5px;
	}
	/* Where there is no room it is there for a screen reader only. */
	@media (max-width: 1279px) {
		.word {
			position: absolute;
			width: 1px;
			height: 1px;
			overflow: hidden;
			clip-path: inset(50%);
		}
	}
	@media (min-width: 1280px) {
		button {
			width: auto !important;
			padding-inline: 8px !important;
		}
	}
</style>
