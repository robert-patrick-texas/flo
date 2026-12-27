<script lang="ts">
	/** The buttons of a wall. They come when the pointer moves or a key reaches them, and go again. */
	import Icon from '../frame/Icon.svelte';
	import type { Turns } from './turns.svelte.ts';

	interface Props {
		turns: Turns;
		/** The dashboard behind it. A screen with a token has none to go to. */
		back: string | undefined;
		idle: boolean;
		/** As large as the page behind them. */
		unit: number;
	}
	let { turns, back, idle, unit }: Props = $props();
	let full = $state(false);
	const can = document.fullscreenEnabled;
	function fill(): void {
		// The browser can refuse it, and then the window stays as it is.
		const done = full ? document.exitFullscreen() : document.documentElement.requestFullscreen();
		void done.catch(() => undefined);
	}
</script>

<svelte:document onfullscreenchange={() => (full = document.fullscreenElement !== null)} />
<div class={['keys t-popup', { idle }]} style:zoom={unit} role="toolbar" aria-label="This screen">
	{#if turns.count > 1}
		<button class="icon-button" onclick={() => turns.go(-1)}>
			<Icon name="left" /><span class="sr-only">Page before</span>
		</button>
		<button class="quiet" aria-pressed={turns.paused} onclick={() => turns.pause()}>
			{turns.paused ? 'Turn pages again' : 'Stay on this page'}
		</button>
		<button class="icon-button" onclick={() => turns.go(1)}>
			<Icon name="right" /><span class="sr-only">Next page</span>
		</button>
	{/if}
	{#if can}<button class="quiet" onclick={fill}>
			{full ? 'Leave full screen' : 'Full screen'}
		</button>{/if}
	<theme-menu></theme-menu>
	{#if back}<a class="quiet" href={back}>Back to the dashboard</a>{/if}
</div>

<style>
	.keys {
		position: fixed;
		z-index: 5;
		bottom: 62px;
		left: 50%;
		display: flex;
		align-items: center;
		gap: 4px;
		padding: 6px 8px;
		translate: -50% 0;
		transition: opacity 160ms var(--ease);
	}
	.idle:not(:focus-within) {
		opacity: 0;
		pointer-events: none;
	}
	a {
		text-decoration: none;
	}
</style>
