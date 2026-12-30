<script lang="ts">
	/** The way from a definition to its traffic, in Explore. */
	import { goto } from '$app/navigation';
	import { focus } from '../state/focus.svelte.ts';
	import { learn } from '../state/names.svelte.ts';
	import type { Term } from '../state/terms.ts';
	interface Props {
		field: string;
		id: string;
		name: string;
		text?: string;
		/** Further terms, for an address in each row of a list. It is a button then: see toHost in entity/open.ts. */
		also?: readonly Term[];
	}
	let { field, id, name, text = 'Show traffic', also }: Props = $props();
	const to = (): string =>
		focus.hrefOf('/explore', {
			selection: [{ field, op: 'is', values: [id] }, ...(also ?? [])],
			time: focus.view.whole
		});
</script>

{#snippet words()}{text}<span class="sr-only">&nbsp;of {name}</span>{/snippet}
{#if also}<button class="quiet" onclick={() => void goto(to())}>{@render words()}</button>
{:else}<a class="quiet" href={to()} onclick={() => learn(field, id, name)}>
		{@render words()}
	</a>{/if}

<style>
	a {
		/* Its words stand on the line of the row. */
		margin-block: -3px;
		text-decoration: none;
	}
</style>
