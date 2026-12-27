<script lang="ts">
	/** What was wrong: every alert that was open in the period, also those that still are. */
	import { api } from '../api/client.ts';
	import { useGet } from '../ask/ask.ts';
	import { count } from '../format.ts';
	import Panel from '../frame/Panel.svelte';
	import { session } from '../state/session.svelte.ts';
	import DataTable, { type Col } from '../table/DataTable.svelte';
	import { DAY } from '../time.ts';
	import { at, chartOf, lasted, type Alert } from './alerts.ts';
	import { KINDS, kindName } from './rules.ts';
	import Severity from './Severity.svelte';

	let { now }: { now: number } = $props();
	const PERIODS = [
		[1, 'Day'],
		[7, 'Week'],
		[30, 'Month'],
		[366, 'Year']
	] as const;
	const LONGEST = 1000;
	let days = $state(7);
	let kind = $state('');
	let limit = $state(100);
	/** The period begins at a full hour, so that the question stays the same for a while. */
	const from = $derived(
		new Date(Math.floor(now / 3_600_000) * 3_600_000 - days * DAY).toISOString()
	);
	const list = useGet(
		() => ['alerts', 'earlier', from, kind, limit],
		(signal) =>
			api.GET('/alerts', {
				params: { query: { state: 'all', from, limit, ...(kind === '' ? {} : { kind }) } },
				signal
			})
	);
	const cols: Col<Alert>[] = [
		{ id: 'state', name: 'State', cell: severity },
		{
			id: 'opened',
			name: 'Opened',
			whole: true,
			text: (a) => at(a.opened_at, now),
			sort: (a) => Date.parse(a.opened_at)
		},
		{ id: 'title', name: 'Alert', cell: title, sort: (a) => a.title },
		{
			id: 'lasted',
			name: 'Lasted',
			text: (a) => (a.closed_at ? lasted(a, now) : 'still open'),
			sort: (a) => (a.closed_at ? Date.parse(a.closed_at) : now) - Date.parse(a.opened_at),
			right: true
		},
		{ id: 'kind', name: 'Kind', text: (a) => kindName(a.kind), sort: (a) => a.kind, minor: true },
		{ id: 'seen', name: 'Seen by', text: (a) => a.seen_by ?? '', minor: true }
	];
</script>

{#snippet severity(a: Alert)}<Severity of={a.severity} ended={a.state === 'closed'} />{/snippet}
{#snippet title(a: Alert)}
	<a href={chartOf(a, now)}>{a.title}</a>
	<p>{a.why}</p>
{/snippet}

<Panel
	title="Earlier"
	ask={list}
	table={(l) => ({
		columns: [
			{ name: 'Opened', time: true },
			{ name: 'Closed', time: true },
			...['Severity', 'Kind', 'Alert', 'Why', 'Rule'].map((name) => ({ name }))
		],
		rows: l.items.map((a) => ({
			cells: [
				Date.parse(a.opened_at),
				a.closed_at ? Date.parse(a.closed_at) : 'still open',
				a.severity,
				kindName(a.kind),
				a.title,
				a.why,
				a.rule.name
			]
		}))
	})}
>
	{#snippet tools()}
		<select class="control" aria-label="Kind of rule" bind:value={kind}>
			<option value="">Every kind</option>
			{#each KINDS as k (k.value)}<option value={k.value}>{k.name}</option>{/each}
		</select>
		<span class="seg small" role="group" aria-label="Period">
			{#each PERIODS as [n, name] (n)}
				<button aria-pressed={days === n} onclick={() => (days = n)}>{name}</button>
			{/each}
		</span>
	{/snippet}
	{#snippet children(l)}
		<DataTable
			caption="Alerts of the period"
			{cols}
			rows={l.items}
			key={(a) => String(a.id)}
			height={620}
			order="-opened"
			nothing={session.may('operator')
				? 'No alert was open in this period.'
				: 'No alert to show from this period.'}
		/>
		{#if l.next}
			<p class="more">
				The newest {count(l.items.length)} of {count(l.total)}.
				{#if limit < LONGEST}<button class="quiet" onclick={() => (limit = LONGEST)}>
						Show more
					</button>
				{:else}Choose a shorter period or one kind to see the others.{/if}
			</p>
		{/if}
	{/snippet}
</Panel>

<style>
	p {
		max-width: 90ch;
		margin: 2px 0 0;
		color: var(--ink-secondary);
		font-size: 13px;
		overflow-wrap: anywhere;
	}
	.more {
		margin-top: 10px;
	}
	select {
		max-width: 170px;
	}
</style>
