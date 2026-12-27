<script lang="ts">
	/** All investigations: the open ones first, and among them the one that changed last. */
	import { goto } from '$app/navigation';
	import Card from '#lib/dashboards/Card.svelte';
	import Shelf from '#lib/dashboards/Shelf.svelte';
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

<Shelf
	title="Investigations"
	label="Find an investigation"
	placeholder="Find by title, ticket or notes"
	choices={STATES}
	ask={list}
	{nothing}
	shown={most}
	most={MOST}
	more={() => (most = Math.min(MOST, most * 2))}
	by="by their words"
	bind:find
	bind:which
>
	{#snippet tools()}
		{#if may}
			<button class="main t-primary" onclick={() => (making = true)}>New investigation</button>
		{/if}
	{/snippet}
	{#snippet card(x)}
		<Card href={focus.href(`/investigations/${x.id}`)} name={x.title} panels={sketchOf(x.pins)}>
			<p>
				{#if x.ticket}<span class="ticket">{x.ticket}</span>{/if}
				{#if !x.open}<span class="ticket">Closed</span>{/if}
				{chartsOf(x)}, by {x.owner}
			</p>
			<p>Changed {at(x.updated_at)}</p>
			{#if x.note}<p class="note">{x.note}</p>{/if}
		</Card>
	{/snippet}
</Shelf>
{#if making}
	<CaseForm
		ondone={(x) => void goto(focus.href(`/investigations/${x.id}`))}
		onclose={() => (making = false)}
	/>
{/if}

<style>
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
</style>
