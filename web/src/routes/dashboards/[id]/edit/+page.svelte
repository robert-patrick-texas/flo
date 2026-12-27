<script lang="ts">
	/** Changes a stored dashboard. */
	import { page } from '$app/state';
	import '#lib/dashboards/add.ts';
	import { idIn, useDashboard } from '#lib/dashboards/boards.svelte.ts';
	import Editor from '#lib/dashboards/Editor.svelte';
	import { useOpening } from '#lib/dashboards/open.svelte.ts';
	import Said from '#lib/frame/Said.svelte';
	import { ROLE_NEEDED } from '#lib/dashboards/words.ts';
	import { troubleOf } from '#lib/frame/states.ts';
	import Waiting from '#lib/frame/Waiting.svelte';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { session } from '#lib/state/session.svelte.ts';

	const id = $derived(idIn(page.params['id']));
	const board = useDashboard(() => (session.may('operator') ? id : null));
	/** What another person saves in the meantime must not take the place of what this one is doing. */
	let first = $state.raw<typeof board.data>();
	$effect(() => {
		if (board.data && board.data.id === id && first?.id !== id && !board.isFetching)
			first = board.data;
	});
	const opening = useOpening(() =>
		first?.id === id && !first?.builtin ? first?.content.focus : undefined
	);
</script>

<svelte:head><title>{first?.name ?? 'Dashboard'} · flo</title></svelte:head>
<main>
	{#if !session.may('operator')}<Said trouble={ROLE_NEEDED} height={320} />
	{:else if id === null}
		<Said height={320} nothing="There is no such dashboard. The list has all that you can open." />
	{:else if board.error && !first}
		<Said trouble={troubleOf(board.error)} height={320} again={() => void board.refetch()} />
	{:else if first?.id !== id || !first}<Waiting height={320} />
	{:else if first.builtin}
		<Said
			height={200}
			nothing="{first.name} comes with flo and stays as it is. Make a copy, and change that."
		/>
		<p>
			<a class="control" href={focus.href('/dashboards/new', { copy: String(first.id) })}>
				Make a copy
			</a>
		</p>
	{:else if opening.failed}<Said trouble={troubleOf(opening.failed)} height={320} />
	{:else if !opening.settled}<Waiting height={320} />
	{:else}
		{#key first.id}<Editor from={first} of={first} />{/key}
	{/if}
</main>

<style>
	p {
		text-align: center;
	}
	.control {
		text-decoration: none;
	}
</style>
