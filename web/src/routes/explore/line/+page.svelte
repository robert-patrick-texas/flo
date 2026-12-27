<script lang="ts">
	import LineView from '#lib/explore/LineView.svelte';
	import { lineIn } from '#lib/explore/subject.ts';
	import Said from '#lib/frame/Said.svelte';
	import { focus } from '#lib/state/focus.svelte.ts';

	const line = $derived(lineIn(focus.terms));
</script>

{#if line}
	<LineView kind={line.kind} id={line.id} />
{:else}
	<Said
		nothing="Choose one interface above, and this page shows it against the rate of its circuit."
		height={320}
	/>
{/if}
