<script lang="ts">
	/** Values that two sources give in two ways. The ranking has already picked one: a person looks whether it was the right one. */
	import { useQueryClient } from '@tanstack/svelte-query';
	import { answer, api, type Schema } from '#lib/api/client.ts';
	import { Change } from '#lib/admin/change.svelte.ts';
	import Filter from '#lib/admin/Filter.svelte';
	import Find from '#lib/admin/Find.svelte';
	import Listing from '#lib/admin/Listing.svelte';
	import { type OrderOf, usePages } from '#lib/admin/lists.ts';
	import Title from '#lib/admin/Title.svelte';
	import { rooted } from '#lib/root.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { notices } from '#lib/state/notices.svelte.ts';
	import type { Col } from '#lib/table/DataTable.svelte';
	import { at } from '#lib/time.ts';

	type Row = Schema['Conflict'];
	type Order = OrderOf<'/conflicts'>;
	let find = $state('');
	const accepted = $derived(focus.option('seen') === '1');
	const client = useQueryClient();
	const change = new Change();
	const conflicts = usePages<Row, Order>(
		() => ['conflicts', find, accepted],
		(page, signal) =>
			api.GET('/conflicts', { params: { query: { ...page, find, accepted } }, signal }),
		''
	);
	async function settle(r: Row, use: 'winner' | 'loser'): Promise<void> {
		const done = await change.during(async () => {
			await answer(
				api.POST('/conflicts/{id}/settle', { params: { path: { id: r.id } }, body: { use } })
			);
		});
		if (!done) return;
		void client.invalidateQueries();
		notices.say(
			use === 'winner'
				? `${r.object} keeps ${r.field} ${r.winner_value || 'empty'}.`
				: `${r.object} has ${r.field} ${r.loser_value} now, as an edit in flo.`
		);
	}
	const cols: Col<Row, Order>[] = [
		{ id: 'object', name: 'What', cell: what, sort: (r) => r.object },
		{ id: 'winner_value', name: 'In force', cell: winner, sort: (r) => r.winner_value },
		{ id: 'loser_value', name: 'Also said', cell: loser, sort: (r) => r.loser_value },
		{
			id: 'first_at',
			name: 'Since',
			whole: true,
			text: (r) => at(r.first_at),
			sort: (r) => r.first_at,
			minor: true
		},
		{ id: 'do', name: 'Do', cell: act }
	];
</script>

{#snippet what(r: Row)}{r.object}<small class="second">{r.field}</small>{/snippet}
{#snippet winner(r: Row)}<b>{r.winner_value || 'Nothing'}</b><small class="second">
		{r.winner}
	</small>{/snippet}
{#snippet loser(r: Row)}{r.loser_value || 'Nothing'}<small class="second">
		{r.loser}
	</small>{/snippet}
{#snippet act(r: Row)}
	{#if !accepted}<button class="quiet" onclick={() => void settle(r, 'winner')}>
			It is right<span class="sr-only">: {r.object}, {r.winner_value}</span>
		</button>{/if}
	{#if r.loser_value}<button class="quiet" onclick={() => void settle(r, 'loser')}>
			Use the other<span class="sr-only">: {r.object}, {r.loser_value}</span>
		</button>{/if}
{/snippet}

<Title
	title="Conflicts"
	lead="Two sources say something else about the same thing. The higher source is in force until someone looks."
>
	<a class="control" href={rooted('/admin/sources')}>Which source wins</a>
</Title>
<Listing
	title={accepted ? 'Looked at' : 'To look at'}
	ask={conflicts}
	{cols}
	key={(r) => String(r.id)}
	nothing={find
		? `No conflict has "${find}" in it.`
		: accepted
			? 'Nobody accepted one yet.'
			: 'All sources agree.'}
>
	{#snippet filters()}
		<Find label="Find a conflict" bind:value={find} />
		<Filter
			label="Show"
			name="seen"
			options={[
				{ value: '', name: 'To look at' },
				{ value: '1', name: 'Looked at' }
			]}
		/>
	{/snippet}
	{#snippet above()}{#if change.rest}<p role="alert">▲ {change.rest}</p>{/if}{/snippet}
</Listing>

<style>
	p {
		margin: 0 0 8px;
		color: var(--ink-error);
	}
</style>
