<script lang="ts">
	/** Asked before a change that is not saved goes away. */
	import Dialog from '../forms/Dialog.svelte';
	let { onstay, onleave }: { onstay: () => void; onleave: () => void } = $props();
</script>

<Dialog title="Your change is not saved" onclose={onstay}>
	<p>Leave it, or go back to the form?</p>
	{#snippet foot()}
		<button class="control" onclick={onstay}>Go back to the form</button>
		<button class="control" onclick={onleave}>Leave it</button>
	{/snippet}
</Dialog>
