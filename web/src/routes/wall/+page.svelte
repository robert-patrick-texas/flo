<script lang="ts">
	/** Which dashboard to show on this screen. One with a token goes to its own. */
	import { goto } from '$app/navigation';
	import { api } from '#lib/api/client.ts';
	import { useGet } from '#lib/ask/ask.ts';
	import Card from '#lib/dashboards/Card.svelte';
	import Cards from '#lib/dashboards/Cards.svelte';
	import { turns } from '#lib/dashboards/boards.svelte.ts';
	import { plural } from '#lib/format.ts';
	import Said from '#lib/frame/Said.svelte';
	import { troubleOf } from '#lib/frame/states.ts';
	import Waiting from '#lib/frame/Waiting.svelte';
	import { rooted } from '#lib/root.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { session } from '#lib/state/session.svelte.ts';

	const display = $derived(session.me?.display === true);
	$effect(() => {
		if (display) void goto(rooted(`/wall/${session.me?.dashboard_id}`), { replace: true });
	});
	const boards = useGet(
		() => ['dashboards', 'wall', turns()],
		(signal) => api.GET('/dashboards', { params: { query: { limit: 1000 } }, signal }),
		() => !display
	);
</script>

<svelte:head><title>Wall screen · flo</title></svelte:head>
{#if !display}
	<main>
		<h1>Show on this screen</h1>
		<p class="lead">
			The dashboard fills the window and turns its pages. A screen where nobody signs in needs a
			token: an admin makes one under Admin, Tokens, and types it at this address on the screen.
			<a href={focus.href('/dashboards')}>Back to the dashboards</a>
		</p>
		{#if boards.error}
			<Said trouble={troubleOf(boards.error)} height={320} again={() => void boards.refetch()} />
		{:else if !boards.data}<Waiting height={320} />
		{:else}
			<Cards>
				{#each boards.data.items as d (d.id)}
					<Card name={d.name} href={focus.href(`/wall/${d.id}`)} panels={d.content.panels}>
						<p>{plural(d.content.panels.length, 'panel')}</p>
					</Card>
				{:else}<li><Said nothing="No dashboard yet. Make one under Dashboards." /></li>{/each}
			</Cards>
		{/if}
	</main>
{/if}

<style>
	.lead {
		margin-bottom: 20px;
	}
</style>
