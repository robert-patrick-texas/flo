<script lang="ts">
	/** Who had to do with a watched or threat range, and whether the firewall stopped it. */
	import Badge from '#lib/admin/Badge.svelte';
	import type { Schema } from '#lib/api/client.ts';
	import type { Asked } from '#lib/ask/ask.ts';
	import { count, words } from '#lib/format.ts';
	import Panel from '#lib/frame/Panel.svelte';
	import { focus } from '#lib/state/focus.svelte.ts';
	import DataTable, { type Col } from '#lib/table/DataTable.svelte';
	import { at, when } from '#lib/time.ts';
	import EndName from './EndName.svelte';
	import { having, pairs, VERDICTS, type Contact } from './security.ts';

	let { ask }: { ask: Asked<Schema['Contacts']> } = $props();
	const all = $derived(ask.data?.items ?? []);
	const chosen = $derived(VERDICTS.find((v) => v.id === focus.option('verdict')));
	const rows = $derived(chosen ? having(all, chosen.id) : all);
	const of = (c: Contact) => VERDICTS.find((v) => v.id === c.verdict);
	const cols: Col<Contact>[] = [
		{
			id: 'verdict',
			name: 'The firewall',
			cell: verdict,
			sort: (c) => VERDICTS.findIndex((v) => v.id === c.verdict)
		},
		{ id: 'host', name: 'Host', cell: host, sort: (c) => c.host.name || c.host.address },
		{
			id: 'way',
			name: 'Direction',
			text: (c) => (c.direction === 'out' ? 'sent to' : 'received from'),
			sort: (c) => c.direction,
			minor: true
		},
		{ id: 'far', name: 'Address in the range', cell: far, sort: (c) => c.far.address },
		{ id: 'range', name: 'Range', cell: range, sort: (c) => c.watch.prefix, minor: true },
		{ id: 'bytes', name: 'Amount', cell: size, sort: (c) => c.bytes, right: true },
		{ id: 'last', name: 'Last', cell: last, sort: (c) => c.last, right: true, minor: true }
	];
	const keyOf = (c: Contact): string => `${c.host.address} ${c.far.address} ${c.direction}`;
</script>

{#snippet verdict(c: Contact)}
	{const v = $derived(of(c))}
	{#if v}<Badge tone={v.tone} text={v.name} />{/if}
	<small class="why">{c.why}</small>
{/snippet}
{#snippet host(c: Contact)}<EndName end={c.host} />{/snippet}
{#snippet far(c: Contact)}<EndName end={c.far} />{/snippet}
{#snippet range(c: Contact)}
	<b class={c.watch.class}>{c.watch.class === 'threat' ? 'Threat' : 'Watched'}</b>
	{c.watch.prefix}
	<small>{c.watch.reason}</small>
	<small>{c.watch.owner}</small>
{/snippet}
{#snippet size(c: Contact)}
	{words(c.bytes, 'bytes')}<small>{count(c.flows)} {c.flows === 1 ? 'flow' : 'flows'}</small>
{/snippet}
{#snippet last(c: Contact)}
	{when(Date.parse(c.last))}<small>first {at(c.first)}</small>
{/snippet}

{#if all.length > 0}
	<div class="tiles" role="group" aria-label="What the firewall did">
		{#each VERDICTS as v (v.id)}
			{const n = $derived(pairs(having(all, v.id)))}
			<button
				class={['t-panel', n > 0 && v.tone]}
				aria-pressed={chosen?.id === v.id}
				onclick={() => focus.setOption('verdict', chosen?.id === v.id ? null : v.id)}
			>
				<span>{v.name}</span>
				<b>{count(n)}</b>
				<small>{n > 0 ? v.next : 'None'}</small>
			</button>
		{/each}
	</div>
{/if}
<div class="grid">
	<Panel
		title={chosen ? chosen.name : 'Contacts'}
		note="From which routers saw them: a sign, and no proof"
		{ask}
		height={320}
		empty={(a) => a.items.length === 0 && a.info.coverage.status === 'complete'}
	>
		<DataTable
			caption="List of contacts"
			{cols}
			{rows}
			key={keyOf}
			height={680}
			nothing={all.length > 0
				? 'No contact of this kind.'
				: 'No contact is known in the part of the period that has data.'}
		/>
	</Panel>
</div>

<style>
	.tiles {
		display: grid;
		grid-template-columns: repeat(4, minmax(0, 1fr));
		gap: 12px;
		margin-bottom: 16px;
	}
	.tiles button {
		display: grid;
		justify-items: start;
		padding: 10px 14px 11px;
		border-radius: min(var(--radius-small), 8px);
		color: var(--ink);
		text-align: left;
	}
	.tiles span {
		color: var(--ink-secondary);
		font-size: 12.5px;
	}
	.tiles b {
		font-size: 26px;
		font-weight: 650;
		line-height: 32px;
		letter-spacing: -0.01em;
		font-variant-numeric: tabular-nums;
	}
	.tiles .error b {
		color: var(--ink-error);
	}
	.tiles .attention b {
		color: var(--ink-attention);
	}
	.tiles button:hover {
		border-color: var(--ink-muted);
	}
	.tiles [aria-pressed='true'] {
		border-color: var(--ink);
		box-shadow: inset 0 -3px 0 var(--ink);
	}
	small {
		display: block;
		color: var(--ink-muted);
		font-size: 12px;
		line-height: 17px;
	}
	.why {
		max-width: 46ch;
		margin-top: 3px;
		color: var(--ink-secondary);
	}
	.threat {
		color: var(--ink-error);
	}
	.threat,
	.watched {
		font-weight: 600;
	}
	@media (max-width: 760px) {
		.tiles {
			grid-template-columns: repeat(2, minmax(0, 1fr));
			gap: 8px;
		}
	}
</style>
