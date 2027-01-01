<script lang="ts">
	/** What the last look at a sample found: where a conversation counted twice or nowhere, and the change that mends it. */
	import type { Schema } from '#lib/api/client.ts';
	import Badge from '#lib/admin/Badge.svelte';
	import { numbered } from '#lib/admin/lists.ts';
	import { ROLES } from '#lib/admin/words.ts';
	import { pageOf } from '#lib/entity/open.ts';
	import { count, percent, words } from '#lib/format.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import DataTable, { type Col } from '#lib/table/DataTable.svelte';
	import { period } from '#lib/time.ts';
	import Mend from './Mend.svelte';

	let { look }: { look: Schema['CountedOnce'] } = $props();
	type Row = Schema['CountedOnceFinding'] & { n: number };
	let mending = $state.raw<Schema['CountedOnceFinding'] | null>(null);
	const cols: Col<Row>[] = $derived([
		{ id: 'kind', name: 'Counted', cell: kind, sort: (r) => r.kind },
		{
			id: 'interface',
			name: 'Interface',
			cell: place,
			sort: (r) => `${r.router.name} ${r.interface.name}`
		},
		{
			id: 'share',
			name: 'Share',
			text: (r) => percent(r.share),
			sort: (r) => r.share,
			right: true
		},
		{
			id: 'bytes',
			name: 'Traffic',
			text: (r) => words(r.bytes, 'bytes'),
			sort: (r) => r.bytes,
			right: true,
			minor: true
		},
		{ id: 'detail', name: 'What, and what to do', cell: detail },
		...(session.may('admin') ? [{ id: 'do', name: 'Do', cell: act }] : [])
	]);
	const looked = $derived(
		look.from && look.to
			? `flo looked at ${count(look.conversations)} conversations, one in ${look.one_in}, of ${period(Date.parse(look.from), Date.parse(look.to))}.`
			: ''
	);
</script>

{#snippet kind(r: Row)}<Badge
		tone="attention"
		text={r.kind === 'twice' ? 'Twice' : 'Nowhere'}
	/>{/snippet}
{#snippet place(r: Row)}
	<a href={pageOf(r.interface)}>{r.interface.name}</a>
	<small class="second">{r.router.name}, {ROLES[r.role].name}</small>
{/snippet}
{#snippet detail(r: Row)}{r.text} <b>{r.next}</b>{/snippet}
{#snippet act(r: Row)}
	{#if r.mend}<button type="button" class="quiet" onclick={() => (mending = r)}>
			Mend<span class="sr-only">: {r.router.name} {r.interface.name}</span>
		</button>{/if}
{/snippet}

{#if look.from === null}
	<p>flo has not looked yet. It looks at each hour ten minutes after its end.</p>
{:else}
	<DataTable
		caption="What counted twice or nowhere"
		{cols}
		rows={numbered(look.items)}
		key={(r) => String(r.n)}
		height={420}
		order="-bytes"
		nothing="No mistake among the conversations that began and ended in this hour."
	/>
	<p>
		{looked}{#if look.total > look.items.length}
			These are the {count(look.items.length)} largest of {count(look.total)} findings.{/if}
	</p>
{/if}
{#if mending?.mend}<Mend
		finding={mending}
		mend={mending.mend}
		onclose={() => (mending = null)}
	/>{/if}

<style>
	b {
		font-weight: 600;
	}
	p {
		margin: 10px 0 0;
		color: var(--ink-secondary);
		font-size: 13px;
	}
</style>
