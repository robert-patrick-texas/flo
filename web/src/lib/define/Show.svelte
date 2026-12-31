<script lang="ts">
	/** The way from a definition to its traffic, in Explore. */
	import { focus } from '../state/focus.svelte.ts';
	import { learn } from '../state/names.svelte.ts';
	interface Props {
		field: string;
		id: string;
		name: string;
		text?: string;
	}
	let { field, id, name, text = 'Show traffic' }: Props = $props();
	const to = $derived(
		focus.hrefOf('/explore', {
			selection: [{ field, op: 'is', values: [id] }],
			time: focus.view.whole
		})
	);
</script>

<a class="quiet" href={to} onclick={() => learn(field, id, name)}>
	{text}<span class="sr-only">&nbsp;of {name}</span>
</a>

<style>
	a {
		/* Its words stand on the line of the row. */
		margin-block: -3px;
		text-decoration: none;
	}
	/* There the next button can stand below it. */
	@media (max-width: 760px) {
		a {
			margin-block: 0;
		}
	}
</style>
