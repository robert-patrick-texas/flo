<script lang="ts">
	/** The address lists that cloud providers publish. People add or leave out ranges here, and the published copy stays. */
	import { useQueryClient } from '@tanstack/svelte-query';
	import { answer, api, type Schema } from '../api/client.ts';
	import { useGet } from '../ask/ask.ts';
	import Dialog from '../forms/Dialog.svelte';
	import { count, plural, words } from '../format.ts';
	import Panel from '../frame/Panel.svelte';
	import { notices } from '../state/notices.svelte.ts';
	import { session } from '../state/session.svelte.ts';
	import DataTable, { type Col } from '../table/DataTable.svelte';
	import { full } from '../time.ts';
	import { allProviders } from './all.ts';
	import Checked from './Checked.svelte';
	import Listed from './Listed.svelte';
	import { readRanges } from './ranges.ts';
	import Show from './Show.svelte';

	type Provider = Schema['Provider'];
	const client = useQueryClient();
	const list = useGet(() => ['/providers'], allProviders);
	let open = $state.raw<Provider | null>(null);
	let draft = $state<Schema['ProviderInput']>({ added: [], left_out: [] });
	function edit(p: Provider): void {
		draft = { added: [...p.added], left_out: [...p.left_out] };
		open = p;
	}
	const text = $derived(JSON.stringify(draft));
	const send = <T,>(p: Provider, dry: { dry_run?: true }) =>
		answer(
			api.PUT('/providers/{id}', {
				params: { path: { id: p.id }, query: { revision: p.revision, ...dry } },
				body: JSON.parse(text) as Schema['ProviderInput']
			})
		) as Promise<T>;
	async function save(p: Provider): Promise<void> {
		await send(p, {});
		notices.say(`The list of ${p.name} is saved.`);
		open = null;
		void client.invalidateQueries();
	}
	const cols: Col<Provider>[] = [
		{ id: 'name', name: 'Provider', text: (p) => p.name, sort: (p) => p.name },
		{
			id: 'prefixes',
			name: 'Ranges',
			text: (p) => count(p.prefixes),
			sort: (p) => p.prefixes,
			right: true
		},
		{
			id: 'own',
			name: 'Changed here',
			text: (p) =>
				[
					p.added.length > 0 ? `${count(p.added.length)} added` : '',
					p.left_out.length > 0 ? `${count(p.left_out.length)} left out` : ''
				]
					.filter(Boolean)
					.join(', ') || 'No',
			minor: true
		},
		{
			id: 'fetched',
			name: 'Fetched',
			text: (p) => (p.fetched_at ? full(Date.parse(p.fetched_at)) : 'Never'),
			sort: (p) => p.fetched_at ?? '',
			minor: true
		},
		{
			id: 'bytes',
			name: 'Traffic, past day',
			text: (p) => words(p.bytes_day, 'bytes'),
			sort: (p) => p.bytes_day,
			right: true
		},
		{ id: 'do', name: '', cell: act }
	];
</script>

{#snippet act(p: Provider)}
	<span class="act">
		<Show field="provider" id={String(p.number)} name={p.name} />
		{#if session.may('operator')}
			<button class="quiet" onclick={() => edit(p)}>
				Change<span class="sr-only">&nbsp;{p.name}</span>
			</button>
		{/if}
	</span>
{/snippet}

<Panel title="Provider lists" note="Rules and groups use them by name" ask={list}>
	{#snippet children(all)}
		<DataTable
			caption="All provider lists"
			{cols}
			rows={all.items}
			key={(p) => String(p.id)}
			nothing="No list has come yet. An admin adds the source, under Admin, Sources."
		/>
	{/snippet}
</Panel>
{#if open}
	{const p = $derived(open)}
	<Dialog title={p.name} onclose={() => (open = null)}>
		<Checked
			{text}
			idle={text === JSON.stringify({ added: p.added, left_out: p.left_out })}
			check={() => send<Schema['Effect']>(p, { dry_run: true })}
			save={() => save(p)}
			oncancel={() => (open = null)}
		>
			{#snippet fields(wrong)}
				<p>
					{plural(p.prefixes, 'range')}. What you add or leave out here stays when the next list
					comes.
				</p>
				<Listed
					label="Add these ranges"
					rows={4}
					read={readRanges}
					error={wrong.of('added')}
					bind:value={draft.added}
				/>
				<Listed
					label="Leave these ranges out"
					rows={4}
					read={readRanges}
					error={wrong.of('left_out')}
					bind:value={draft.left_out}
				/>
			{/snippet}
		</Checked>
	</Dialog>
{/if}

<style>
	p {
		margin: 0;
	}
	.act {
		display: flex;
		justify-content: end;
		gap: 2px;
	}
</style>
