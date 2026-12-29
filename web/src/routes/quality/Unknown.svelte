<script lang="ts">
	/** Traffic whose addresses no range explains, or that stood where its range says it cannot be. */
	import type { Schema } from '#lib/api/client.ts';
	import { UNKNOWN } from '#lib/admin/words.ts';
	import { count, words } from '#lib/format.ts';
	import { pageOf } from '#lib/entity/open.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import { numbered } from '#lib/admin/lists.ts';
	import { rooted } from '#lib/root.ts';
	import DataTable, { type Col } from '#lib/table/DataTable.svelte';

	interface Props {
		rows: readonly Schema['UnknownTraffic'][];
		total: number;
		nothing?: string | undefined;
	}
	let {
		rows,
		total,
		nothing = 'Every enterprise address stands in a known range, at its own site.'
	}: Props = $props();
	type Row = Schema['UnknownTraffic'] & { n: number };
	const cols: Col<Row>[] = $derived([
		{ id: 'prefix', name: 'Addresses', text: (r) => r.prefix, sort: (r) => r.prefix },
		{ id: 'kind', name: 'What is wrong', cell: kind, sort: (r) => UNKNOWN[r.kind] },
		{
			id: 'router',
			name: 'Entered at',
			text: (r) => r.site_of_router.name,
			href: (r) => pageOf(r.site_of_router),
			sort: (r) => r.site_of_router.name
		},
		{
			id: 'hosts',
			name: 'Hosts',
			text: (r) => count(r.hosts),
			sort: (r) => r.hosts,
			right: true,
			minor: true
		},
		{
			id: 'bytes',
			name: 'Traffic',
			text: (r) => words(r.bytes, 'bytes'),
			sort: (r) => r.bytes,
			right: true
		},
		...(session.may('admin') ? [{ id: 'do', name: 'Do', cell: add }] : [])
	]);
</script>

{#snippet kind(r: Row)}
	{UNKNOWN[r.kind]}
	<small class="second">{r.detail}</small>
{/snippet}
{#snippet add(r: Row)}
	{#if r.kind === 'no-range'}<a
			href={rooted(`/admin/addresses?show=entries&add=${encodeURIComponent(r.prefix)}`)}
		>
			Add a range<span class="sr-only">: {r.prefix}</span>
		</a>{:else if r.kind === 'from-firewall' || r.kind === 'around-firewall'}<a
			href={rooted('/admin/places')}
		>
			Its site<span class="sr-only">: {r.prefix}</span>
		</a>{/if}
{/snippet}

<div>
	<DataTable
		caption="Unknown traffic"
		{cols}
		rows={numbered(rows)}
		key={(r) => String(r.n)}
		height={420}
		order="-bytes"
		{nothing}
	/>
	{#if total > rows.length}<p>The {count(rows.length)} largest of {count(total)}.</p>{/if}
</div>

<style>
	/* As in Listing.svelte: hidden words must not leave the box that scrolls. */
	div :global(.scroll) {
		position: relative;
	}
	p {
		margin: 10px 0 0;
	}
</style>
