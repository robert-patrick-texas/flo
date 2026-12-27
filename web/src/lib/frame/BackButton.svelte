<script lang="ts">
	/** Back one step. A step back takes the focus away: it returns to this button, or goes on after the last step. */
	import { afterNavigate } from '$app/navigation';
	import { focus } from '../state/focus.svelte.ts';
	import Icon from './Icon.svelte';

	let { onlast }: { onlast: () => void } = $props();
	let button = $state<HTMLButtonElement | null>(null);
	let stepping = false;
	afterNavigate(() => {
		if (stepping && button) button.focus();
		else if (stepping) onlast();
		stepping = false;
	});
</script>

{#if focus.steps > 0}
	<button bind:this={button} class="quiet" onclick={() => ((stepping = true), focus.back())}>
		<Icon name="back" size={15} /><span>Back one step</span>
	</button>
{/if}

<style>
	@media (max-width: 760px) {
		span {
			display: none;
		}
	}
</style>
