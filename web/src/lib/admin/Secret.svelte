<script lang="ts">
	/** A new token, once. When this window closes, nobody can see it again. */
	import type { Schema } from '../api/client.ts';
	import { copyText } from '../copy.ts';
	import Dialog from '../forms/Dialog.svelte';

	let { made, onclose }: { made: Schema['NewToken']; onclose: () => void } = $props();
	let field: HTMLInputElement;
	let said = $state('');
	async function copy(): Promise<void> {
		said = (await copyText(made.secret, field))
			? 'Copied.'
			: 'The browser did not copy it. Select the text and copy it yourself.';
	}
</script>

<Dialog title="The token of {made.token.name}" {onclose}>
	<p>
		Copy it now. flo shows it only once.
		{#if made.token.kind === 'display'}On the screen, open <b>/wall</b> and type this token.{/if}
	</p>
	<div>
		<input readonly aria-label="Token" value={made.secret} bind:this={field} />
		<button class="control" onclick={() => void copy()}>Copy</button>
	</div>
	<p role="status">{said}</p>
	{#snippet foot()}<button class="control" onclick={onclose}>I have it</button>{/snippet}
</Dialog>

<style>
	div {
		display: flex;
		gap: 8px;
	}
	input {
		flex: 1;
		min-width: 0;
		height: max(32px, var(--touch));
		padding: 0 10px;
		border: 1px solid var(--edge-control);
		border-radius: var(--corner);
		background: var(--surface-alt);
		color: var(--ink);
		font-family: var(--font-mono);
	}
	p {
		min-height: 20px;
		margin: 0 0 10px;
	}
</style>
