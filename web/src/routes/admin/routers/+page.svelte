<script lang="ts">
	/** Routers that may send, and senders that wait for a yes. */
	import { answer, api, type Schema } from '#lib/api/client.ts';
	import Badge from '#lib/admin/Badge.svelte';
	import { Change } from '#lib/admin/change.svelte.ts';
	import Filter from '#lib/admin/Filter.svelte';
	import Find from '#lib/admin/Find.svelte';
	import Listing from '#lib/admin/Listing.svelte';
	import { usePages } from '#lib/admin/lists.ts';
	import RouterForm from '#lib/admin/RouterForm.svelte';
	import Senders from '#lib/admin/Senders.svelte';
	import Title from '#lib/admin/Title.svelte';
	import { at, KEEPERS, NAMERS, STATES } from '#lib/admin/words.ts';
	import { count, plural } from '#lib/format.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { notices } from '#lib/state/notices.svelte.ts';
	import type { Col } from '#lib/table/DataTable.svelte';

	type Row = Schema['Router'];
	let find = $state('');
	let adding = $state(false);
	let chosen = $state.raw<ReadonlySet<number>>(new Set());
	const change = new Change();
	const only = $derived(focus.option('only'));
	const routers = usePages(
		() => ['routers', find, focus.option('state'), only],
		(page, signal) =>
			api.GET('/routers', {
				params: {
					query: {
						...page,
						find,
						state: (focus.option('state') ?? 'on') as 'on' | 'disabled' | 'all',
						...(only === 'trouble' ? { trouble: true } : {})
					}
				},
				signal
			})
	);
	function toggle(id: number): void {
		const next = new Set(chosen);
		if (!next.delete(id)) next.add(id);
		chosen = next;
	}
	/** Only those that are still on the page: nobody asks a router that they do not see. */
	const picked = $derived((routers.data?.items ?? []).filter((r) => chosen.has(r.id)));
	async function discover(): Promise<void> {
		const ids = picked.map((r) => r.id);
		const done = await change.during(async () => {
			await answer(api.POST('/routers/discover', { body: { routers: ids } }));
		});
		if (!done) return;
		chosen = new Set();
		notices.say(`flo asks ${plural(ids.length, 'router')} for the interfaces.`, {
			link: { href: '/admin/jobs', text: 'Jobs' }
		});
	}
	const cols: Col<Row>[] = [
		{ id: 'pick', name: 'Choose', cell: pick },
		{ id: 'name', name: 'Router', cell: name, sort: (r) => r.name },
		{ id: 'state', name: 'State', cell: state, sort: (r) => (r.enabled ? r.health.state : 'z') },
		{ id: 'site', name: 'Site', text: (r) => r.site.name, sort: (r) => r.site.name },
		{
			id: 'interfaces',
			name: 'Interfaces',
			cell: interfaces,
			sort: (r) => r.without_role,
			right: true
		},
		{
			id: 'from',
			name: 'Names from',
			text: (r) => NAMERS.find((n) => n.value === r.interfaces_from)?.name ?? '',
			sort: (r) => r.interfaces_from,
			minor: true
		},
		{ id: 'asked', name: 'Last asked', cell: asked, sort: (r) => r.discovered_at, minor: true }
	];
</script>

{#snippet pick(r: Row)}<input
		type="checkbox"
		aria-label="Choose {r.name}"
		checked={chosen.has(r.id)}
		onchange={() => toggle(r.id)}
	/>{/snippet}
{#snippet name(r: Row)}<a href="/admin/routers/{r.id}">{r.name}</a><small>
		{r.address}
	</small>{/snippet}
{#snippet state(r: Row)}
	{#if r.enabled}<Badge tone={STATES[r.health.state].tone} text={STATES[r.health.state].name} />
	{:else}<Badge tone="neutral" text="Disabled" />{/if}
{/snippet}
{#snippet interfaces(r: Row)}
	{count(r.interfaces)}
	{#if r.without_role > 0}<small>
			<a href="/admin/interfaces?router={r.id}&role=not-set">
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
	<button class="control" onclick={() => (adding = true)}>Add a router</button>
</Title>
<div class="senders"><Senders /></div>
<Listing
	title="Routers"
	ask={routers}
	{cols}
	key={(r) => String(r.id)}
	order="name"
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
		<a class="quiet" href="/admin/imports?kind=routers">Import a file</a>
	{/snippet}
	{#snippet above()}
		<p class="bar">
			<button
				class="control"
				aria-disabled={picked.length === 0 || change.busy}
				onclick={() => picked.length > 0 && void discover()}
			>
				Ask for interfaces now
			</button>
			<span role="status">
				{picked.length === 0
					? 'Choose routers first.'
					: `${plural(picked.length, 'router')} chosen`}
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
	small {
		display: block;
		color: var(--ink-muted);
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
