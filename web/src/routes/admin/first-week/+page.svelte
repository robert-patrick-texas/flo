<script lang="ts">
	/** First week: is each new router measured right? Below the table stands the first one with something to fix, or the one that a person opens. */
	import Filter from '#lib/admin/Filter.svelte';
	import Title from '#lib/admin/Title.svelte';
	import { api, type Schema } from '#lib/api/client.ts';
	import { useGet } from '#lib/ask/ask.ts';
	import { phone } from '#lib/explore/screen.ts';
	import { count, plural } from '#lib/format.ts';
	import Panel from '#lib/frame/Panel.svelte';
	import Said from '#lib/frame/Said.svelte';
	import { troubleOf } from '#lib/frame/states.ts';
	import { rooted } from '#lib/root.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import DataTable, { type Col } from '#lib/table/DataTable.svelte';
	import Fixes from './Fixes.svelte';
	import State from './State.svelte';
	import { CHECKS, fixes, headline, nameOf, says, toFix } from './words.ts';

	type Row = Schema['RouterChecks'];
	const ROUTERS =
		'https://github.com/robert-patrick-texas/flo/blob/main/docs/operations/routers.md';
	const news = $derived(focus.option('show') !== 'all');
	const checks = useGet(
		() => ['routers', 'checks', news],
		(signal) => api.GET('/routers/checks', { params: { query: news ? {} : { all: true } }, signal })
	);
	const proposals = useGet(
		() => ['interfaces', 'proposals', undefined],
		(signal) => api.GET('/interfaces/proposals', { signal })
	);
	const rows = $derived(checks.data?.items ?? []);
	/** Whether flo has a router at all: that is another next step than none in its first days. */
	const any = useGet(
		() => ['routers', 'any'],
		(signal) => api.GET('/routers', { params: { query: { limit: 1, state: 'all' } }, signal }),
		() => checks.data?.total === 0
	);
	const days = $derived(checks.data?.limits.find((l) => l.key === 'router-days')?.value);
	const opened = $derived(
		rows.find((r) => r.router.id === focus.option('router')) ??
			rows.find((r) => toFix(r).length > 0)
	);
	const cells = $derived({
		sends,
		fields,
		timeouts,
		clock,
		loss,
		roles,
		'counted-once': once,
		bytes
	});
	const cols: Col<Row>[] = $derived([
		{ id: 'router', name: 'Router', cell: name, sort: (r: Row) => r.router.name },
		...CHECKS.map((c) => ({ id: c.id, name: c.name, cell: cells[c.id] }))
	]);
	const good = (r: Row): number => r.checks.filter((c) => c.state === 'good').length;
	const FIRST = 50;
	/** How many cards stand on a phone. The table counts its rows itself. */
	let cards = $state(FIRST);
</script>

{#snippet state(r: Row, id: Schema['RouterCheck']['id'])}
	{const check = $derived(r.checks.find((c) => c.id === id))}
	{#if check}<State {check} />{/if}
{/snippet}
{#snippet sends(r: Row)}{@render state(r, 'sends')}{/snippet}
{#snippet fields(r: Row)}{@render state(r, 'fields')}{/snippet}
{#snippet timeouts(r: Row)}{@render state(r, 'timeouts')}{/snippet}
{#snippet clock(r: Row)}{@render state(r, 'clock')}{/snippet}
{#snippet loss(r: Row)}{@render state(r, 'loss')}{/snippet}
{#snippet roles(r: Row)}{@render state(r, 'roles')}{/snippet}
{#snippet once(r: Row)}{@render state(r, 'counted-once')}{/snippet}
{#snippet bytes(r: Row)}{@render state(r, 'bytes')}{/snippet}
{#snippet name(r: Row)}
	<button
		class="quiet name"
		aria-pressed={r === opened}
		onclick={() => focus.setOption('router', r.router.id)}
	>
		{r.router.name}
	</button>
	<small class="second">{r.site.name}, day {count(r.day)}</small>
{/snippet}

<Title
	title="First week"
	says={checks.data && headline(checks.data, news)}
	lead={days === undefined
		? undefined
		: `flo checks each router for its first ${plural(days, 'day')}. Mend what says Fix, then trust its totals.`}
>
	<Filter
		label="Show"
		name="show"
		options={[
			{ value: '', name: 'New' },
			{ value: 'all', name: 'All' }
		]}
	/>
</Title>
<div class="grid">
	<Panel
		title="New routers"
		note={rows.length > 0 ? count(rows.length) : ''}
		ask={checks}
		height={240}
	>
		{#if rows.length === 0}
			{#if any.error}
				<Said trouble={troubleOf(any.error)} again={() => void any.refetch()} />
			{:else if any.data?.total === 0}
				<p>No router yet. When one sends, it shows here.</p>
				<ol>
					<li>
						<a href={ROUTERS} target="_blank" rel="noreferrer">Set a router up</a>, so that it sends
						to this server.
					</li>
					<li><a href={rooted('/admin/routers')}>Accept it</a> when it waits under Routers.</li>
				</ol>
			{:else if any.data}
				<p>
					No router is in its first days, and none says Fix.
					<button class="quiet" onclick={() => focus.setOption('show', 'all')}>Show all</button>
				</p>
			{/if}
		{:else if !phone.current}
			<DataTable
				caption="New routers"
				{cols}
				{rows}
				key={(r) => r.router.id}
				first={FIRST}
				height={560}
			/>
		{:else}
			<ul>
				{#each rows.slice(0, cards) as r (r.router.id)}
					<li>
						{@render name(r)}
						<dl>
							{#each r.checks.filter((c) => says(c)) as c (c.id)}
								<div>
									<dt>{nameOf(c.id)}</dt>
									<dd><State check={c} /></dd>
								</div>
							{/each}
							<div>
								<dt>{good(r)} of {r.checks.length} checks</dt>
								<dd class="good">Good</dd>
							</div>
						</dl>
					</li>
				{/each}
			</ul>
			{#if rows.length > cards}
				<p class="more">
					{count(cards)} of {count(rows.length)} shown.
					<button class="quiet" onclick={() => (cards += FIRST)}>
						Show more<span class="sr-only">: New routers</span>
					</button>
				</p>
			{/if}
		{/if}
	</Panel>
	{#if opened}
		<Panel title={fixes(opened)} ask={checks}>
			<Fixes row={opened} {proposals} />
		</Panel>
	{/if}
</div>

<style>
	p,
	ol {
		margin: 0 0 8px;
	}
	ol {
		padding-left: 20px;
	}
	.name {
		margin-left: -6px;
		font-weight: 600;
	}
	.good {
		color: var(--ink-good);
	}
	ul {
		display: grid;
		gap: 12px;
		margin: 0;
		padding: 0;
		list-style: none;
	}
	ul li {
		padding: 10px 12px;
		border: 1px solid var(--border);
		border-radius: var(--corner);
	}
	dl {
		display: grid;
		gap: 6px;
		margin: 8px 0 0;
	}
	dl div {
		display: flex;
		justify-content: space-between;
		gap: 12px;
	}
	dt,
	dd {
		margin: 0;
	}
	dd {
		text-align: right;
	}
	.more {
		margin: 12px 0 0;
		color: var(--ink-muted);
		font-size: 12.5px;
	}
</style>
