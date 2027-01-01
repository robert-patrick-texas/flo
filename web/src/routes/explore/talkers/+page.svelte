<script lang="ts">
	/** Who talks the most: eight short lists about what is chosen, side by side. One question gives all of them. */
	import { SvelteSet } from 'svelte/reactivity';
	import { api, type Schema } from '#lib/api/client.ts';
	import { useGet } from '#lib/ask/ask.ts';
	import Choice from '#lib/explore/Choice.svelte';
	import Choices from '#lib/explore/Choices.svelte';
	import { oneOf } from '#lib/explore/fields.ts';
	import TalkersPanel from '#lib/explore/TalkersPanel.svelte';
	import { focus } from '#lib/state/focus.svelte.ts';

	const ROWS = [
		{ id: 'host', name: 'Hosts', field: { id: 'near.host', name: 'Host' } },
		{ id: 'site', name: 'Sites', field: { id: 'near.site', name: 'Site' } },
		{ id: 'app', name: 'Applications', field: { id: 'app', name: 'Application' } }
	] as const;
	const LISTS = [
		{ list: 'volume', title: 'Volume', note: 'In and out together', measure: 'bytes' },
		{ list: 'received', title: 'Received', note: 'What came in', measure: 'bytes' },
		{ list: 'sent', title: 'Sent', note: 'What went out', measure: 'bytes' },
		{ list: 'packets', title: 'Packets', note: 'In and out together', measure: 'packets' },
		{
			list: 'connections',
			title: 'Connections',
			note: 'A long one counts once',
			measure: 'hosts'
		},
		{
			list: 'clients',
			title: 'Most clients',
			note: 'Hosts that contacted it',
			ofApp: 'Hosts that began to use it',
			measure: 'hosts'
		},
		{
			list: 'destinations',
			title: 'Most destinations',
			note: 'Hosts it contacted',
			ofApp: 'Hosts contacted with it',
			measure: 'hosts'
		},
		{ list: 'grew', title: 'Grew most', note: 'More than the period before', measure: 'bytes' }
	] as const;
	/** All rows come at once: they cost no more than ten, and the button All needs no new question. */
	const MOST = 50;

	const rows = $derived(oneOf(ROWS, focus.option('rows'), 'host'));
	/** The lists that show all of their rows. */
	const open = new SvelteSet<string>();
	const question = $derived<Schema['TopTalkersQuery']>({
		...focus.ask(rows.field.id),
		by: rows.id,
		limit: MOST
	});
	const talkers = useGet(
		() => ['top-talkers', question],
		(signal) => api.POST('/top-talkers', { body: question, signal })
	);
	/** The choice of the kind that the rows are of is left out of the question. */
	const chosen = $derived(focus.picked(rows.field.id).length > 0);
	const note = $derived(
		talkers.data?.both_ends
			? 'Each with all of its own traffic. What two of them exchange is in both rows, so the rows add up to more than the total.'
			: undefined
	);
</script>

<Choices {note}>
	<Choice
		label="Rows"
		options={ROWS}
		value={rows.id}
		onchoose={(r) => focus.setOption('rows', r === 'host' ? null : r)}
	/>
</Choices>
{#if chosen}
	<p>
		These are not only your choice, so that you can choose another one.
		{#if rows.id !== 'app'}
			For the other end of your choice, open
			<a href={focus.href('/explore/conversations')}>Conversations</a>.
		{/if}
	</p>
{/if}
<div class="lists">
	{#each LISTS as { list, title, note: about, measure, ...more } (list)}
		<div>
			<TalkersPanel
				{title}
				note={rows.id === 'app' && 'ofApp' in more ? more.ofApp : about}
				{list}
				{measure}
				ask={talkers}
				by={rows.field}
				all={open.has(list)}
				ontoggle={() => open.delete(list) || open.add(list)}
			/>
		</div>
	{/each}
</div>

<style>
	p {
		margin: 0 0 12px;
		color: var(--ink-secondary);
		font-size: 13px;
	}
	.lists {
		display: grid;
		grid-template-columns: repeat(4, minmax(0, 1fr));
		gap: 16px;
	}
	/* A panel takes 12 columns: here they are those of its own cell. */
	.lists > div {
		display: grid;
		grid-template-columns: repeat(12, minmax(0, 1fr));
	}
	@media (max-width: 1800px) {
		.lists {
			grid-template-columns: repeat(2, minmax(0, 1fr));
		}
	}
	@media (max-width: 760px) {
		.lists {
			grid-template-columns: minmax(0, 1fr);
			gap: 12px;
		}
	}
</style>
