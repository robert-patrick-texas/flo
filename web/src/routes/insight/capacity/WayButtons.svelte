<script lang="ts">
	/** Each way of a line by itself: the buttons for a panel that shows one of them. The selection can say which one already. */
	import { focus } from '#lib/state/focus.svelte.ts';
	import { DIRS, type Dir } from './use.ts';

	let { dir, onchoose }: { dir: Dir; onchoose: (dir: Dir) => void } = $props();
</script>

{#if focus.oneWay === undefined}
	<div class="seg small" role="group" aria-label="Which way">
		{#each DIRS as d (d)}
			<button aria-pressed={dir === d} onclick={() => onchoose(d)}>
				{d === 'in' ? 'In' : 'Out'}
			</button>
		{/each}
	</div>
{/if}
