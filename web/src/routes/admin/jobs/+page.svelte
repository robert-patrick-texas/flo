<script lang="ts">
	/** What the worker does and did: imports, discovery, rebuilds, and clean-up. */
	import { useQueryClient } from '@tanstack/svelte-query';
	import { answer, api, type Schema } from '#lib/api/client.ts';
	import Badge from '#lib/admin/Badge.svelte';
	import { Change } from '#lib/admin/change.svelte.ts';
	import Filter from '#lib/admin/Filter.svelte';
	import Listing from '#lib/admin/Listing.svelte';
	import { usePages } from '#lib/admin/lists.ts';
	import Title from '#lib/admin/Title.svelte';
	import { type Tone } from '#lib/admin/words.ts';
	import { percent } from '#lib/format.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { notices } from '#lib/state/notices.svelte.ts';
	import type { Col } from '#lib/table/DataTable.svelte';
	import { at } from '#lib/time.ts';

	type Row = Schema['Job'];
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
	const jobs = usePages(
		() => ['jobs', wanted],
		(page, signal) =>
			api.GET('/jobs', {
				params: { query: { ...page, ...(wanted ? { state: wanted } : {}) } },
				signal
			})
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
		{
			id: 'good',
			name: 'Last good run',
			whole: true,
			text: (r) => at(r.last_good_at, ''),
			minor: true
		},
		{ id: 'do', name: 'Do', cell: act }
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
	lead="Work that nobody has to wait for. A job that stopped half way can run again: nothing counts twice."
/>
<Listing title="Jobs" ask={jobs} {cols} key={(r) => String(r.id)} nothing="No job in this list.">
	{#snippet filters()}
		<Filter
			label="Show"
			name="state"
			options={[
				{ value: '', name: 'All of them' },
				...Object.entries(STATE).map(([value, s]) => ({ value, name: s.name }))
			]}
		/>
	{/snippet}
	{#snippet above()}{#if change.rest}<p role="alert">▲ {change.rest}</p>{/if}{/snippet}
</Listing>

<style>
	.bad,
	p {
		color: var(--ink-error);
	}
	p {
		margin: 0 0 8px;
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
