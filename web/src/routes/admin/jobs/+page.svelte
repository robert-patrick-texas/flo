<script lang="ts">
	/** What the worker does and did: first the jobs that a person may want to look at, and then one row for each kind of routine work. */
	import { useQueryClient } from '@tanstack/svelte-query';
	import { answer, api, type Schema } from '#lib/api/client.ts';
	import Badge from '#lib/admin/Badge.svelte';
	import { Change } from '#lib/admin/change.svelte.ts';
	import Filter from '#lib/admin/Filter.svelte';
	import Listing from '#lib/admin/Listing.svelte';
	import { usePages } from '#lib/admin/lists.ts';
	import Title from '#lib/admin/Title.svelte';
	import { type Tone } from '#lib/admin/words.ts';
	import { count, percent } from '#lib/format.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { notices } from '#lib/state/notices.svelte.ts';
	import type { Col } from '#lib/table/DataTable.svelte';
	import { at } from '#lib/time.ts';
	import { DOES } from './kinds.ts';

	type Row = Schema['Job'];
	type Kind = Schema['JobKind'];
	const STATE: Record<Row['state'], { name: string; tone: Tone }> = {
		waiting: { name: 'Waiting', tone: 'neutral' },
		running: { name: 'Running', tone: 'attention' },
		done: { name: 'Done', tone: 'good' },
		failed: { name: 'Failed', tone: 'error' },
		cancelled: { name: 'Stopped', tone: 'neutral' }
	};
	const client = useQueryClient();
	const change = new Change();
	const wanted = $derived(focus.option('state') ?? '');
	/** The kind of routine work whose runs the list shows. */
	const kind = $derived(focus.option('kind') ?? '');
	const asked = $derived({
		...(kind ? { kind } : { view: 'notable' as const }),
		...(wanted ? { state: wanted } : {})
	});
	const jobs = usePages(
		() => ['jobs', asked],
		(page, signal) => api.GET('/jobs', { params: { query: { ...page, ...asked } }, signal })
	);
	const kinds = usePages(
		() => ['jobs', 'kinds'],
		(_, signal) => api.GET('/jobs/kinds', { signal })
	);
	async function stop(r: Row): Promise<void> {
		const done = await change.during(async () => {
			await answer(api.POST('/jobs/{id}/cancel', { params: { path: { id: r.id } } }));
		});
		if (!done) return;
		void client.invalidateQueries({ queryKey: ['jobs'] });
		notices.say('flo stops the job.');
	}
	const cols: Col<Row>[] = [
		{ id: 'what', name: 'Job', cell: what },
		{ id: 'state', name: 'State', cell: state },
		{ id: 'created', name: 'Asked for', whole: true, text: (r) => at(r.created_at), minor: true },
		{ id: 'ended', name: 'Ended', whole: true, text: (r) => at(r.ended_at, 'Not yet') },
		{ id: 'do', name: 'Do', cell: act }
	];
	const kindCols: Col<Kind>[] = [
		{ id: 'kind', name: 'Kind', cell: does },
		{ id: 'runs', name: 'Runs', text: (k) => count(k.runs), right: true },
		{ id: 'failed', name: 'Failed', text: (k) => count(k.failed), right: true },
		{
			id: 'last',
			name: 'Last run',
			whole: true,
			text: (k) => (k.running ? 'Runs now' : at(k.last_at)),
			minor: true
		},
		{ id: 'good', name: 'Last good run', whole: true, text: (k) => at(k.last_good_at) }
	];
</script>

{#snippet what(r: Row)}
	<!-- A line does not end inside a date. -->
	{#each (r.summary || r.kind).split(/(\d{4}-\d\d-\d\d)/) as part, i (i)}{#if i % 2}<span
				class="date"
			>
				{part}
			</span>{:else}{part}{/if}{/each}
	<small class="second">{r.kind}{r.by ? `, by ${r.by}` : ''}</small>
	{#if r.error}<small class="second bad">▲ {r.error}</small>{/if}
{/snippet}
{#snippet does(k: Kind)}
	<a href={focus.href('/admin/jobs', { ...focus.options(), kind: k.kind })}>{k.kind}</a>
	<small class="second">{DOES[k.kind]}</small>
{/snippet}
{#snippet state(r: Row)}
	<Badge tone={STATE[r.state].tone} text={STATE[r.state].name} />
	{#if r.state === 'running'}
		<progress value={r.progress} max="1" aria-label="How far it is">{percent(r.progress)}</progress>
	{/if}
{/snippet}
{#snippet act(r: Row)}
	{#if r.state === 'waiting' || r.state === 'running'}<button
			class="quiet"
			onclick={() => void stop(r)}
		>
			Stop<span class="sr-only">: {r.summary || r.kind}</span>
		</button>{/if}
{/snippet}

<Title
	title="Jobs"
	lead={`${kind ? 'Here are the runs of this kind, also those that people asked for. ' : 'Here is what waits or runs, what people asked for, and what failed and has not worked since. '}A job that stopped half way can run again: nothing counts twice.`}
/>
<Listing
	title={kind ? `Runs of ${kind}` : 'Jobs'}
	ask={jobs}
	{cols}
	key={(r) => String(r.id)}
	nothing={kind || wanted ? 'No job in this list.' : 'No job to look at.'}
>
	{#snippet filters()}
		<Filter
			label="Show"
			name="state"
			options={[
				{ value: '', name: 'Any state' },
				...Object.entries(STATE).map(([value, s]) => ({ value, name: s.name }))
			]}
		/>
		{#if kind}<button class="control" onclick={() => focus.setOption('kind', null)}>
				Back to all kinds
			</button>{/if}
	{/snippet}
	{#snippet above()}{#if change.rest}<p role="alert">▲ {change.rest}</p>{/if}{/snippet}
</Listing>
<div class="routine">
	<Listing
		title="Routine work"
		ask={kinds}
		cols={kindCols}
		key={(k) => k.kind}
		chosen={(k) => k.kind === kind}
		note={(k) => (k.error ? `▲ ${k.error}` : '')}
		nothing="No routine work in the past 30 days."
	/>
</div>

<style>
	.bad,
	p {
		color: var(--ink-error);
	}
	p {
		margin: 0 0 8px;
	}
	.routine {
		margin-top: 20px;
	}
	.date {
		white-space: nowrap;
	}
	progress {
		display: block;
		width: 90px;
		margin-top: 4px;
		accent-color: var(--action);
	}
</style>
