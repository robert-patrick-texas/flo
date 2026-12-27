<script lang="ts">
	/** Where flo gets addresses, routers and names from by itself, and which source wins. */
	import { useQueryClient } from '@tanstack/svelte-query';
	import { answer, api, type Schema } from '#lib/api/client.ts';
	import Acts from '#lib/admin/Acts.svelte';
	import Badge from '#lib/admin/Badge.svelte';
	import { Change } from '#lib/admin/change.svelte.ts';
	import Listing from '#lib/admin/Listing.svelte';
	import { usePages } from '#lib/admin/lists.ts';
	import Ranking from '#lib/admin/Ranking.svelte';
	import Remove from '#lib/admin/Remove.svelte';
	import SourceForm from '#lib/admin/SourceForm.svelte';
	import { sourceName } from '#lib/admin/sources.ts';
	import Title from '#lib/admin/Title.svelte';
	import { count } from '#lib/format.ts';
	import { notices } from '#lib/state/notices.svelte.ts';
	import type { Col } from '#lib/table/DataTable.svelte';
	import { at, DAY, length } from '#lib/time.ts';

	type Row = Schema['Source'];
	let editing = $state.raw<Row | 'new' | null>(null);
	let removing = $state.raw<Row | null>(null);
	const client = useQueryClient();
	const change = new Change();
	const sources = usePages(
		() => ['sources'],
		(_, signal) => api.GET('/sources', { signal })
	);
	async function run(r: Row, hold: boolean): Promise<void> {
		const done = await change.during(async () => {
			await answer(
				api.POST('/sources/{id}/run', {
					params: { path: { id: r.id }, query: hold ? { hold } : {} }
				})
			);
		});
		if (!done) return;
		void client.invalidateQueries({ queryKey: ['jobs'] });
		notices.say(
			hold ? `flo reads ${r.name}, and changes nothing by itself.` : `flo reads ${r.name}.`,
			{
				link: hold
					? { href: '/admin/imports', text: 'Imports' }
					: { href: '/admin/jobs', text: 'Jobs' }
			}
		);
	}
	const SOON = 30 * DAY;
	const ends = (r: Row): string | undefined => {
		if (!r.secret_expires_at) return undefined;
		const left = Date.parse(r.secret_expires_at) - Date.now();
		if (left > SOON) return undefined;
		return left <= 0
			? 'Its password or token has ended'
			: `Its password or token ends in ${length(left / 1000)}`;
	};
	const cols: Col<Row>[] = [
		{ id: 'name', name: 'Source', cell: name, sort: (r) => r.name },
		{ id: 'state', name: 'State', cell: state },
		{
			id: 'objects',
			name: 'Supplies',
			text: (r) => count(r.objects),
			sort: (r) => r.objects,
			right: true,
			minor: true
		},
		{
			id: 'good',
			name: 'Last good run',
			whole: true,
			text: (r) => at(r.last_good_at),
			sort: (r) => r.last_good_at,
			minor: true
		},
		{ id: 'do', name: 'Do', cell: act }
	];
</script>

{#snippet name(r: Row)}
	{r.name}
	<small class="second">{[sourceName(r.kind), r.address].filter(Boolean).join(', ')}</small>
{/snippet}
{#snippet state(r: Row)}
	{const soon = $derived(ends(r))}
	{#if !r.enabled}<Badge tone="neutral" text="Disabled" />
	{:else if r.last_error}<Badge tone="error" text="Failed" /><small class="second">
			{r.last_error}
		</small>
	{:else if r.last_good_at || r.kind === 'csv'}<Badge tone="good" text="Good" />
	{:else}<Badge tone="attention" text="Not read yet" />{/if}
	{#if soon}<small class="second soon">◆ {soon}</small>{/if}
{/snippet}
{#snippet act(r: Row)}
	{#if r.kind !== 'csv'}<Acts
			name={r.name}
			onchange={() => (editing = r)}
			ondelete={() => (removing = r)}
		>
			{#if r.enabled}
				<button class="quiet" onclick={() => void run(r, false)}>
					Read now<span class="sr-only">: {r.name}</span>
				</button>
				<button class="quiet" onclick={() => void run(r, true)}>
					Only plan<span class="sr-only">: {r.name}</span>
				</button>
			{/if}
		</Acts>{/if}
{/snippet}

<Title
	title="Sources"
	lead="flo reads these by itself. A routine change is published at once. One that would remove a large part waits under Imports for a yes."
>
	<button class="control" onclick={() => (editing = 'new')}>Add a source</button>
</Title>
<Listing
	title="Sources"
	ask={sources}
	{cols}
	key={(r) => String(r.id)}
	order="name"
	nothing="No source yet. Add one, or import files by hand."
>
	{#snippet above()}{#if change.rest}<p class="bad" role="alert">▲ {change.rest}</p>{/if}{/snippet}
</Listing>
<div class="ranking"><Ranking /></div>
{#if editing}<SourceForm
		source={editing === 'new' ? undefined : editing}
		onclose={() => (editing = null)}
	/>{/if}
{#if removing}
	{const r = $derived(removing)}
	<Remove
		name={r.name}
		onclose={() => (removing = null)}
		send={() =>
			api.DELETE('/sources/{id}', {
				params: { path: { id: r.id }, query: { revision: r.revision } }
			})}
	>
		<p>
			What it supplies goes too: {count(r.objects)} now. Where that is much, disable the source first.
		</p>
	</Remove>
{/if}

<style>
	/* A URL has no place to break, and on a phone it would push the buttons out of sight. */
	.second {
		overflow-wrap: anywhere;
	}
	.soon {
		color: var(--ink-attention);
	}
	.bad {
		margin: 0 0 8px;
		color: var(--ink-error);
	}
	.ranking {
		margin-top: 20px;
	}
	p {
		margin: 0;
	}
</style>
