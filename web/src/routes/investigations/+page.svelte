<script lang="ts">
	/** All investigations: the open ones first, and among them the one that changed last. */
	import { goto } from '$app/navigation';
	import Card from '#lib/dashboards/Card.svelte';
	import Cards from '#lib/dashboards/Cards.svelte';
	import { count } from '#lib/format.ts';
	import Said from '#lib/frame/Said.svelte';
	import { troubleOf } from '#lib/frame/states.ts';
	import Waiting from '#lib/frame/Waiting.svelte';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import { at } from '#lib/time.ts';
	import CaseForm from './CaseForm.svelte';
	import { chartsOf, sketchOf } from './pins.ts';
	import { useList } from './store.svelte.ts';

	const PAGE = 24;
	/** The API gives no more at once. */
	const MOST = 100;
	const STATES = [
		['open', 'Open'],
		['closed', 'Closed'],
		['', 'All']
	] as const;
	let which = $state<(typeof STATES)[number][0]>('open');
	let find = $state('');
	/** What the list is asked for: the text, once the typing stops. */
	let words = $state('');
	const PAUSE = 250;
	$effect(() => {
		const text = find.trim();
		const wait = setTimeout(() => (words = text), PAUSE);
		return () => clearTimeout(wait);
	});
	let most = $state(PAGE);
	let making = $state(false);
	const may = $derived(session.may('operator'));
	const list = useList(() => ({
		limit: most,
		...(which ? { open: which === 'open' } : {}),
		...(words ? { find: words } : {})
	}));
	const items = $derived(list.data?.items ?? []);
	const nothing = $derived(
		words
			? `No investigation has "${words}" in its title, its ticket or its notes.`
			: which === 'closed'
				? 'No investigation is closed.'
				: may
					? 'Nothing is under investigation. Open the menu of any chart and choose "Pin to an investigation", or begin with an empty one.'
					: 'Nothing is under investigation. An operator can pin charts to one.'
	);
</script>

<svelte:head><title>Investigations · flo</title></svelte:head>
<main>
	<div class="top">
		<h1>Investigations</h1>
		<input
			type="search"
			aria-label="Find an investigation"
			placeholder="Find by title, ticket or notes"
			maxlength={200}
			bind:value={find}
		/>
		<div class="seg" role="group" aria-label="Which ones">
			{#each STATES as [id, name] (id)}
				<button aria-pressed={which === id} onclick={() => (which = id)}>{name}</button>
			{/each}
		</div>
		{#if may}
			<button class="main t-primary" onclick={() => (making = true)}>New investigation</button>
		{/if}
	</div>
	{#if list.error}
		<Said trouble={troubleOf(list.error)} height={320} again={() => void list.refetch()} />
	{:else if !list.data}<Waiting height={320} />
	{:else if items.length === 0}<Said height={320} {nothing} />
	{:else}
		<Cards old={list.isPlaceholderData}>
			{#each items as x (x.id)}
				<Card href={focus.href(`/investigations/${x.id}`)} name={x.title} panels={sketchOf(x.pins)}>
					<p>
						{#if x.ticket}<span class="ticket">{x.ticket}</span>{/if}
						{#if !x.open}<span class="ticket">Closed</span>{/if}
						{chartsOf(x)}, by {x.owner}
					</p>
					<p>Changed {at(x.updated_at)}</p>
					{#if x.note}<p class="note">{x.note}</p>{/if}
				</Card>
			{/each}
		</Cards>
		{#if list.data.next && most === MOST}
			<p class="more">
				These are {count(items.length)} of {count(list.data.total)}. Find the others by their words.
			</p>
		{:else if list.data.next}
			<button class="control more" onclick={() => (most = Math.min(MOST, most * 2))}>
				Show more: {count(items.length)} of {count(list.data.total)}
			</button>
		{/if}
	{/if}
</main>
{#if making}
	<CaseForm
		ondone={(x) => void goto(focus.href(`/investigations/${x.id}`))}
		onclose={() => (making = false)}
	/>
{/if}

<style>
	.top {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 10px 12px;
		margin-bottom: 20px;
	}
	h1 {
		min-height: 0;
		margin-right: 12px;
		font-size: 28px;
		line-height: 36px;
	}
	input {
		width: min(260px, 100%);
		height: max(32px, var(--touch));
		padding: 0 10px;
		border: 1px solid var(--edge-control);
		border-radius: var(--corner);
		background: var(--surface);
		color: var(--ink);
	}
	.main {
		height: max(32px, var(--touch));
		margin-left: auto;
		padding: 0 14px;
		border: 0;
		border-radius: var(--corner);
		font-weight: 600;
	}
	.ticket {
		display: inline-block;
		margin-right: 6px;
		padding: 0 6px;
		border: 1px solid var(--border);
		border-radius: 4px;
		color: var(--ink);
		overflow-wrap: anywhere;
	}
	.note {
		display: -webkit-box;
		overflow: hidden;
		-webkit-box-orient: vertical;
		-webkit-line-clamp: 2;
		line-clamp: 2;
		overflow-wrap: anywhere;
	}
	.more {
		width: fit-content;
		margin: 20px auto 0;
	}
</style>
