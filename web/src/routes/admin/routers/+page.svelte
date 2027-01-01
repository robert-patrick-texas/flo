<script lang="ts">
	/** Routers that may send, and senders that wait for a yes. */
	import { answer, api, type Schema } from '#lib/api/client.ts';
	import Badge from '#lib/admin/Badge.svelte';
	import { Change } from '#lib/admin/change.svelte.ts';
	import Filter from '#lib/admin/Filter.svelte';
	import Find from '#lib/admin/Find.svelte';
	import Listing from '#lib/admin/Listing.svelte';
	import { chosenWords, MOST, type OrderOf, shownState, usePages } from '#lib/admin/lists.ts';
	import { Picks } from '#lib/admin/picks.ts';
	import RouterForm from '#lib/admin/RouterForm.svelte';
	import Senders from '#lib/admin/Senders.svelte';
	import Title from '#lib/admin/Title.svelte';
	import { KEEPERS, NAMERS, STATES } from '#lib/admin/words.ts';
	import { distinct } from '#lib/explore/distinct.ts';
	import { count, plural } from '#lib/format.ts';
	import { rooted } from '#lib/root.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { notices } from '#lib/state/notices.svelte.ts';
	import type { Col } from '#lib/table/DataTable.svelte';
	import { at } from '#lib/time.ts';

	type Row = Schema['Router'];
	type Order = OrderOf<'/routers'>;
	let find = $state('');
	let adding = $state(false);
	const chosen = new Picks();
	const change = new Change();
	const only = $derived(focus.option('only'));
	const routers = usePages<Row, Order>(
		() => ['routers', find, shownState(), only],
		(page, signal) =>
			api.GET('/routers', {
				params: {
					query: {
						...page,
						find,
						state: shownState(),
						...(only === 'trouble' ? { trouble: true } : {})
					}
				},
				signal
			}),
		'name'
	);
	const rows = $derived(distinct(routers.data?.items ?? [], (r) => String(r.id)));
	/** Only those that are still on the page: nobody asks a router that they do not see. */
	const picked = $derived(rows.filter((r) => chosen.has(r.id)));
	const some = $derived(picked.length > 0 && picked.length <= MOST);
	async function discover(): Promise<void> {
		const ids = picked.map((r) => r.id);
		const done = await change.during(async () => {
			await answer(api.POST('/routers/discover', { body: { routers: ids } }));
		});
		if (!done) return;
		chosen.clear();
		notices.say(`flo asks ${plural(ids.length, 'router')} for the interfaces.`, {
			link: { href: rooted('/admin/jobs'), text: 'Jobs' }
		});
	}
	const cols: Col<Row, Order>[] = [
		{ id: 'pick', name: 'Choose', cell: pick },
		{ id: 'name', name: 'Router', cell: name, sort: (r) => r.name },
		{ id: 'state', name: 'State', cell: state, sort: (r) => (r.enabled ? r.health.state : 'z') },
		{ id: 'site', name: 'Site', text: (r) => r.site.name, sort: (r) => r.site.name },
		{
			id: 'without_role',
			name: 'Interfaces',
			cell: interfaces,
			sort: (r) => r.without_role,
			right: true
		},
		{
			id: 'interfaces_from',
			name: 'Names from',
			text: (r) => NAMERS.find((n) => n.value === r.interfaces_from)?.name ?? '',
			sort: (r) => r.interfaces_from,
			minor: true
		},
		{
			id: 'discovered_at',
			name: 'Last asked',
			cell: asked,
			sort: (r) => r.discovered_at,
			minor: true
		}
	];
</script>

{#snippet pick(r: Row)}<input
		type="checkbox"
		aria-label="Choose {r.name}"
		checked={chosen.has(r.id)}
		onchange={() => chosen.toggle(r.id)}
	/>{/snippet}
{#snippet name(r: Row)}<a href={rooted(`/admin/routers/${r.id}`)}>{r.name}</a><small class="second">
		{r.address}
	</small>{/snippet}
{#snippet state(r: Row)}
	{#if r.enabled}<Badge tone={STATES[r.health.state].tone} text={STATES[r.health.state].name} />
	{:else}<Badge tone="neutral" text="Disabled" />{/if}
{/snippet}
{#snippet interfaces(r: Row)}
	{count(r.interfaces)}
	{#if r.without_role > 0}<small class="second">
			<a href={rooted(`/admin/interfaces?router=${r.id}&role=not-set`)}>
				{count(r.without_role)} without a role
			</a>
		</small>{/if}
{/snippet}
{#snippet asked(r: Row)}
	{#if r.discover_error}<span class="bad">▲ {r.discover_error}</span>{:else}{at(
			r.discovered_at
		)}{/if}
{/snippet}

<Title title="Routers" lead="flo keeps flows only from the routers in this list.">
	<a class="control" href={rooted('/admin/first-week')}>First week</a>
	<button class="control" onclick={() => (adding = true)}>Add a router</button>
</Title>
<div class="senders"><Senders /></div>
<Listing
	title="Routers"
	ask={routers}
	{cols}
	key={(r) => String(r.id)}
	chosen={(r) => chosen.has(r.id)}
	nothing={find
		? `No router has "${find}" in it.`
		: 'No router yet. Add one, or accept a sender above.'}
>
	{#snippet filters()}
		<Find label="Find a router" bind:value={find} />
		<Filter label="Show" name="state" options={KEEPERS} />
		<Filter
			label="Only"
			name="only"
			options={[
				{ value: '', name: 'All of them' },
				{ value: 'trouble', name: 'Those with a fault' }
			]}
		/>
		<a class="quiet" href={rooted('/admin/imports?kind=routers')}>Import a file</a>
	{/snippet}
	{#snippet above()}
		<p class="bar">
			<button
				class="control"
				aria-disabled={!some || change.busy}
				onclick={() => some && void discover()}
			>
				Ask for interfaces now
			</button>
			<span role="status">
				{chosenWords(picked.length, 'router')}
			</span>
			{#if change.rest}<span class="bad" role="alert">▲ {change.rest}</span>{/if}
		</p>
	{/snippet}
</Listing>
{#if adding}<RouterForm onclose={() => (adding = false)} />{/if}

<style>
	.senders {
		margin-bottom: 20px;
	}
	.bar {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 6px 12px;
		margin: 0 0 8px;
		color: var(--ink-secondary);
		font-size: 13px;
	}
	.bad {
		color: var(--ink-error);
	}
</style>
