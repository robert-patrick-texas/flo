<script lang="ts">
	/** One router for an admin: whether it sends, what it sends, its interfaces, and what happened to it. */
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { answer, api } from '#lib/api/client.ts';
	import { useGet } from '#lib/ask/ask.ts';
	import Badge from '#lib/admin/Badge.svelte';
	import { Change } from '#lib/admin/change.svelte.ts';
	import InterfaceList from '#lib/admin/InterfaceList.svelte';
	import { numbered } from '#lib/admin/lists.ts';
	import Remove from '#lib/admin/Remove.svelte';
	import RouterForm from '#lib/admin/RouterForm.svelte';
	import RouterReport from '#lib/admin/RouterReport.svelte';
	import Tiles, { type Tile } from '#lib/admin/Tiles.svelte';
	import Title from '#lib/admin/Title.svelte';
	import { measured, perSecond, STATES } from '#lib/admin/words.ts';
	import { percent } from '#lib/format.ts';
	import Panel from '#lib/frame/Panel.svelte';
	import Said from '#lib/frame/Said.svelte';
	import { troubleOf } from '#lib/frame/states.ts';
	import Waiting from '#lib/frame/Waiting.svelte';
	import { notices } from '#lib/state/notices.svelte.ts';
	import DataTable from '#lib/table/DataTable.svelte';
	import { at, length } from '#lib/time.ts';

	const id = $derived(Number(page.params.id));
	const path = $derived({ path: { id } });
	const router = useGet(
		() => ['routers', id],
		(signal) => api.GET('/routers/{id}', { params: path, signal })
	);
	const report = useGet(
		() => ['routers', id, 'report'],
		(signal) => api.GET('/routers/{id}/report', { params: path, signal })
	);
	const events = useGet(
		() => ['router-events', id],
		(signal) => api.GET('/router-events', { params: { query: { router: id, limit: 100 } }, signal })
	);
	let open = $state<'change' | 'delete' | null>(null);
	const change = new Change();
	const r = $derived(router.data);
	const h = $derived(r?.health);
	const tiles = $derived.by((): Tile[] => {
		if (!h) return [];
		// The API gives 0 for what nobody measured.
		const heard = measured(h);
		const sends = h.state === 'reporting';
		const rate = (n: number): string => (heard ? perSecond(n) : 'Not known');
		const off = Math.abs(h.clock_ms);
		return [
			{ name: 'Records now', value: rate(h.records_per_second) },
			{ name: 'Average, past day', value: rate(h.average) },
			{ name: 'Highest 10 seconds', value: rate(h.peak), note: at(h.peak_at, '') },
			{
				name: 'Lost in the past hour',
				value: sends ? percent(h.lost) : 'Not known',
				tone: sends && h.lost > 0 ? 'error' : undefined
			},
			{
				name: 'Last packet',
				value: h.last
					? at(h.last).replace(/^\w+, /, '')
					: h.state === 'unknown'
						? 'Not known'
						: 'Never'
			},
			{
				name: 'Clock',
				value: !heard
					? 'Not known'
					: off < 1000
						? 'Right'
						: `${length(off / 1000)} ${h.clock_ms > 0 ? 'behind' : 'ahead'}`,
				note: heard && !sends ? 'when it last sent' : undefined,
				tone: heard && off > 60_000 ? 'attention' : undefined
			}
		];
	});
	const EVENT: Record<string, string> = {
		'template-changed': 'Template changed',
		restarted: 'Restarted',
		silent: 'Went silent',
		back: 'Sends again',
		sampled: 'Began to sample',
		'egress-metering': 'Metered when leaving too',
		clock: 'Clock changed',
		'unknown-interface': 'Unknown interface',
		'domain-gone': 'A part of it is silent'
	};
	async function ask(): Promise<void> {
		const done = await change.during(async () => {
			await answer(api.POST('/routers/discover', { body: { routers: [id] } }));
		});
		if (done) notices.say(`flo asks ${r?.name ?? 'the router'} for its interfaces.`);
	}
</script>

{#if router.error}<Said
		trouble={troubleOf(router.error)}
		height={320}
		again={() => void router.refetch()}
	/>
{:else if !r || !h}<Waiting height={320} />
{:else}
	<Title title={r.name} lead="{r.address}, at {r.site.name}. {r.note ?? ''}">
		<button class="control" onclick={() => (open = 'change')}>Change</button>
		<button class="control" aria-disabled={change.busy} onclick={() => void ask()}>
			Ask for interfaces now
		</button>
		<button class="control" onclick={() => (open = 'delete')}>Delete</button>
	</Title>
	<p class="state">
		{#if r.enabled}<Badge tone={STATES[h.state].tone} text={STATES[h.state].name} />
		{:else}<Badge tone="neutral" text="Disabled" />{/if}
		{#each h.faults as f, i (i)}<span class="bad">▲ {f}</span>{/each}
		{#if r.discover_error}<span class="bad">▲ {r.discover_error}</span>{/if}
		{#if change.rest}<span class="bad" role="alert">▲ {change.rest}</span>{/if}
		<a href="/routers/{r.id}">Its traffic</a>
	</p>
	<Tiles {tiles} />
	<div class="grid">
		<Panel title="What it sends" span={7} ask={report}>
			{#snippet children(x)}<RouterReport report={x} />{/snippet}
		</Panel>
		<Panel title="What happened to it" span={5} ask={events}>
			{#snippet children(list)}<DataTable
					caption="What happened to it"
					rows={numbered(list.items)}
					height={420}
					key={(e) => String(e.n)}
					cols={[
						{ id: 'at', name: 'When', text: (e) => at(e.at), sort: (e) => e.at },
						{ id: 'kind', name: 'What', text: (e) => EVENT[e.kind] ?? e.kind },
						{ id: 'detail', name: 'Detail', text: (e) => e.detail }
					]}
					nothing="Nothing happened yet."
				/>{/snippet}
		</Panel>
	</div>
	<InterfaceList router={id} />
	{#if open === 'change'}<RouterForm router={r} onclose={() => (open = null)} />{/if}
	{#if open === 'delete'}<Remove
			name={r.name}
			onclose={() => (open = null)}
			onsaved={() => void goto('/admin/routers')}
			send={() =>
				api.DELETE('/routers/{id}', { params: { ...path, query: { revision: r.revision } } })}
		>
			<p>Its past flows stay. If it still sends, it comes back to the senders that wait.</p>
		</Remove>{/if}
{/if}

<style>
	.state {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 4px 14px;
		margin: 0 0 14px;
	}
	.bad {
		color: var(--ink-error);
	}
	.grid {
		margin: 16px 0 20px;
	}
	p {
		margin: 0;
	}
</style>
