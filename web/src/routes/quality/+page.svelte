<script lang="ts">
	/** Data quality: can I trust these numbers? One block for each reason why not, and each of them can fail alone. */
	import { useQueryClient } from '@tanstack/svelte-query';
	import { api } from '#lib/api/client.ts';
	import { useGet, useStatus } from '#lib/ask/ask.ts';
	import { countedUpTo } from '#lib/admin/enterprise.ts';
	import { onChange } from '#lib/admin/follow.svelte.ts';
	import { useNoRole } from '#lib/admin/lists.ts';
	import { periodQuery } from '#lib/admin/period.ts';
	import { gaps, worstFirst } from '#lib/admin/runs.ts';
	import Tiles from '#lib/admin/Tiles.svelte';
	import { spaceFor, shareIn } from '#lib/admin/words.ts';
	import { count, percent, plural } from '#lib/format.ts';
	import Panel from '#lib/frame/Panel.svelte';
	import PeriodPicker from '#lib/frame/PeriodPicker.svelte';
	import Said from '#lib/frame/Said.svelte';
	import { ageOf, hasFlows, missing, troubleOf } from '#lib/frame/states.ts';
	import { rooted } from '#lib/root.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import { partOf } from '#lib/state/terms.ts';
	import { clock, period } from '#lib/time.ts';
	import Balance from './Balance.svelte';
	import CountedOnce from './CountedOnce.svelte';
	import Coverage from './Coverage.svelte';
	import { gapsOf } from './coverage.ts';
	import Faults from './Faults.svelte';
	import Imports from './Imports.svelte';
	import Loss from './Loss.svelte';
	import NoRole from './NoRole.svelte';
	import Times from './Times.svelte';
	import Unknown from './Unknown.svelte';

	/** Worked out at each request: "today" is another day after midnight. */
	const query = () => periodQuery(focus.time, Date.now());
	const ask = () => ({ ...query() });
	const quality = useGet(
		() => ['quality', 'headline', { time: focus.time }],
		(signal) => api.GET('/quality', { params: { query: query() }, signal })
	);
	const coverage = useGet(
		() => ['quality', 'coverage', focus.time],
		(signal) => api.GET('/quality/coverage', { params: { query: query() }, signal })
	);
	const loss = useGet(
		() => ['quality', 'loss', focus.time],
		(signal) => api.GET('/quality/loss', { params: { query: query() }, signal })
	);
	const faults = useGet(
		() => ['quality', 'routers', focus.time],
		(signal) => api.GET('/quality/routers', { params: { query: query() }, signal })
	);
	const unknown = useGet(
		() => ['quality', 'unknown', focus.time],
		(signal) => api.GET('/quality/unknown', { params: { query: query() }, signal })
	);
	const balance = useGet(
		() => ['quality', 'balance', focus.time],
		(signal) => api.GET('/quality/balance', { params: { query: query() }, signal })
	);
	const once = useGet(
		() => ['quality', 'counted-once'],
		(signal) => api.GET('/quality/counted-once', { signal })
	);
	const imports = useGet(
		() => ['quality', 'imports'],
		(signal) => api.GET('/quality/imports', { signal })
	);
	const noRole = useNoRole();
	const collectors = useGet(
		() => ['collectors'],
		(signal) => api.GET('/collectors', { signal }),
		() => session.may('admin')
	);
	const status = useStatus();
	/** Nothing is wrong with what is not there yet. */
	const nothing = $derived(
		status.data?.routers_expected === 0
			? 'No router yet. An admin adds them under Admin, Routers.'
			: undefined
	);

	/** Only the headline knows when a new minute is here. The blocks below it follow, so that the page is about one moment. */
	const client = useQueryClient();
	onChange(
		() => quality.data?.info.to,
		() =>
			void client.invalidateQueries({
				predicate: ({ queryKey }) => queryKey[0] === 'quality' && queryKey[1] !== 'headline'
			})
	);

	let rows = $state(20);
	const info = $derived(quality.data?.info);
	const flows = $derived(info !== undefined && hasFlows(info.newest));
	/** "40 s old", or that there is none. */
	const age = $derived(info ? ageOf(info) : 'not known');
	const silent = $derived(missing(info));
	const sites = $derived(coverage.data ? worstFirst(coverage.data.sites) : []);
	const broken = $derived(sites.filter((s) => gaps(s) > 0).length);
	const alone = $derived(sites.filter((s) => s.no_router).map((s) => s.site.name));
	const clocks = $derived(
		new Set(faults.data?.items.filter((f) => f.fault === 'clock').map((f) => f.router.id)).size
	);

	const tiles = $derived.by(() => {
		const q = quality.data;
		const s = status.data;
		const admin = session.may('admin');
		return [
			...(info
				? [
						{
							name: 'Newest data',
							value: flows ? clock(Date.parse(info.newest)) : 'None',
							note: age
						}
					]
				: []),
			...(s
				? [
						{
							name: 'Routers sending',
							value: `${count(s.routers_reporting)} of ${count(s.routers_expected)}`,
							note: 'now, and not in the period',
							tone: s.routers_reporting < s.routers_expected ? ('attention' as const) : undefined
						}
					]
				: []),
			...(q
				? [
						{
							name: 'In no known range',
							value: shareIn(q, q.unknown_enterprise),
							note: 'of the traffic of the enterprise'
						},
						{
							name: 'Without an application',
							value: shareIn(q, q.unclassified),
							href: focus.href('/applications')
						},
						{
							name: 'Without an organization',
							value: shareIn(q, q.no_organization),
							href: focus.href('/organizations')
						},
						{
							name: 'Sources disagree',
							value: count(q.conflicts),
							href: admin ? rooted('/admin/conflicts') : undefined
						}
					]
				: []),
			...(s
				? [
						{
							name: 'Waiting to be stored',
							value: count(s.spool_records),
							note: `records, ${percent(s.spool_share)} of the spool`,
							tone: s.spool_share >= 0.5 ? ('error' as const) : undefined
						},
						spaceFor(s.disk_days_left),
						countedUpTo(s.servers_counted)
					]
				: [])
		];
	});
</script>

<svelte:head><title>Data quality · flo</title></svelte:head>
<main>
	<div class="hero">
		<div>
			<h1>{quality.data?.headline ?? 'Data quality'}</h1>
			<p class="lead">
				{#if info}{period(Date.parse(info.from), Date.parse(info.to))}{focus.view.part
						? ', a part of the chosen period'
						: ''}. {flows ? `The newest data is ${age}` : age}.
				{:else}Can you trust these numbers?{/if}
			</p>
		</div>
		<PeriodPicker now={info ? partOf(info) : null} />
	</div>
	{#if quality.error}
		<div class="t-panel failed">
			<Said trouble={troubleOf(quality.error)} again={() => void quality.refetch()} />
		</div>
	{/if}
	{#if silent.length > 0}
		<div class="banner t-attention" role="status">
			<ul>
				{#each silent.slice(0, 5) as line, i (i)}<li>{line}</li>{/each}
				{#if silent.length > 5}<li>And {silent.length - 5} more, in the tables below.</li>{/if}
			</ul>
		</div>
	{/if}
	<div class="tiles"><Tiles {tiles} /></div>
	<div class="grid">
		<Panel
			title="Coverage"
			note={coverage.data
				? `${count(broken)} of ${plural(sites.length, 'site')} with a gap`
				: undefined}
			ask={coverage}
			pin={{ source: 'getCoverage', ask }}
			height={320}
			table={(g) => gapsOf(g, info)}
			steps={[10, 20, 50, 100, 250, 1000].filter(
				(s, i, all) => s < sites.length || (all[i - 1] ?? 0) < sites.length
			)}
			bind:step={rows}
			stepNames={['Fewer sites', 'More sites']}
		>
			{#snippet children(grid)}
				{#if sites.length === 0}<Said
						nothing="No site yet. An admin adds them under Admin, Places."
					/>
				{:else}
					<Coverage {grid} {info} rows={sites.slice(0, rows)} />
					{#if sites.length > rows}<p class="rest">
							{plural(sites.length - rows, 'more site')}{broken <= rows ? ', all complete' : ''}
						</p>{/if}
					{#if alone.length > 0}<p class="rest">
							No router counts what leaves {alone.slice(0, 12).join(', ')}{alone.length > 12
								? ` and ${alone.length - 12} more`
								: ''}. Look at the roles of the interfaces there.
						</p>{/if}
				{/if}
			{/snippet}
		</Panel>
		<Panel
			title="Routers that need attention"
			note={faults.data ? count(faults.data.total) : undefined}
			ask={faults}
		>
			{#snippet children(list)}<Faults rows={list.items} {nothing} />{/snippet}
		</Panel>
		<Panel
			title="Interfaces with no role"
			note={noRole.data ? count(noRole.data.total) : undefined}
			span={6}
			ask={noRole}
		>
			{#snippet children(list)}<NoRole rows={list.items} total={list.total} {nothing} />{/snippet}
		</Panel>
		<Panel title="Records lost on the way" span={6} ask={loss} pin={{ source: 'getLoss', ask }}>
			{#snippet children(grid)}<Loss loss={grid} {info} />{/snippet}
		</Panel>
		<Panel
			title="Unknown traffic"
			note={unknown.data ? count(unknown.data.total - unknown.data.no_fault) : undefined}
			span={7}
			ask={unknown}
		>
			{#snippet children(list)}<Unknown {list} {nothing} />{/snippet}
		</Panel>
		<Panel title="In against out" span={5} ask={balance}>
			{#snippet children(b)}<Balance balance={b} />{/snippet}
		</Panel>
		<Panel title="Counted once" ask={once}>
			{#snippet children(look)}<CountedOnce {look} />{/snippet}
		</Panel>
		<Panel title="Four times of a flow" span={7} ask={quality}>
			{#snippet children(q)}
				<Times
					newest={flows ? q.info.newest : null}
					{age}
					{clocks}
					collector={collectors.data?.items[0]}
				/>
			{/snippet}
		</Panel>
		<Panel title="Imports" span={5} ask={imports}>
			{#snippet children(list)}<Imports rows={list.items} />{/snippet}
		</Panel>
	</div>
</main>

<style>
	.tiles {
		margin-bottom: 16px;
	}
	.failed {
		margin-bottom: 16px;
		border-radius: min(var(--radius-small), 8px);
	}
	ul {
		margin: 0;
		padding: 0;
		list-style: none;
	}
	.rest {
		margin: 10px 0 0;
		color: var(--ink-secondary);
		font-size: 13px;
	}
</style>
