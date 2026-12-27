<script lang="ts">
	import LineView from '#lib/explore/LineView.svelte';
	import { subjectOf } from '#lib/explore/subject.ts';
	import Said from '#lib/frame/Said.svelte';
	import { focus } from '#lib/state/focus.svelte.ts';

	const subject = $derived(subjectOf(focus.terms));
</script>

{#if subject.kind === 'interface' || subject.kind === 'circuit'}
	<LineView kind={subject.kind} id={subject.id} />
{:else}
	<Said
		nothing="Choose one interface above, and this page shows it against the rate of its circuit."
		height={320}
	/>
{/if}
