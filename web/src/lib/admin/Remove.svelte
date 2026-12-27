<script lang="ts">
	/** Asks once more before something is deleted. The API refuses while something uses it, and says what does. */
	import type { Snippet } from 'svelte';
	import Editor from './Editor.svelte';
	interface Props {
		name: string;
		onclose: () => void;
		send: () => Promise<{ data?: unknown; error?: unknown; response: Response }>;
		onsaved?: () => void;
		/** What stays, or what goes with it. */
		children?: Snippet;
		main?: string;
		said?: string;
	}
	let {
		name,
		onclose,
		send,
		onsaved,
		children,
		main = 'Delete',
		said = `${name} is deleted.`
	}: Props = $props();
</script>

<Editor title="{main} {name}?" plain danger {main} {said} {onclose} {send} {onsaved}>
	{#if children}{@render children()}{:else}<p>
			This cannot be undone. To try it first, disable it: then you can take it back.
		</p>{/if}
</Editor>

<style>
	p {
		margin: 0;
	}
</style>
