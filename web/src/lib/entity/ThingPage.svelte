<script lang="ts">
	/** The page of one thing. One that is not there gives one message, and not the same one from each panel. */
	import type { Snippet } from 'svelte';
	import { ApiProblem } from '../api/client.ts';
	import Said from '../frame/Said.svelte';
	import { troubleOf } from '../frame/states.ts';

	/** `error` is that of the question about the thing itself. */
	let { error, children }: { error: Error | null; children: Snippet } = $props();
</script>

<main>
	{#if error instanceof ApiProblem && error.problem.status === 404}
		<Said trouble={troubleOf(error)} height={320} />
	{:else}{@render children()}{/if}
</main>
