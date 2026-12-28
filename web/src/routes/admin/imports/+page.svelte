<script lang="ts">
	/** Files and sources that changed flo, and those that wait for a yes. */
	import { api, type Schema } from '#lib/api/client.ts';
	import Badge from '#lib/admin/Badge.svelte';
	import { kindName, stateOf, waits } from '#lib/admin/imports.ts';
	import Listing from '#lib/admin/Listing.svelte';
	import { usePages } from '#lib/admin/lists.ts';
	import Title from '#lib/admin/Title.svelte';
	import Upload from '#lib/admin/Upload.svelte';
	import { rooted } from '#lib/root.ts';
	import type { Col } from '#lib/table/DataTable.svelte';
	import { at } from '#lib/time.ts';
	import { useKept } from '../audit/kept.ts';

	type Row = Schema['Import'];
	const imports = usePages(
		() => ['imports'],
		(page, signal) => api.GET('/imports', { params: { query: page }, signal })
	);
	const kept = useKept();
	const waiting = $derived((imports.data?.items ?? []).filter(waits).length);
	const cols: Col<Row>[] = [
		{ id: 'name', name: 'Import', cell: name, sort: (r) => r.name },
		{ id: 'state', name: 'State', cell: state, sort: (r) => stateOf(r).name },
		{ id: 'at', name: 'When', whole: true, text: (r) => at(r.at), sort: (r) => r.at },
		{ id: 'by', name: 'By', text: (r) => r.by, sort: (r) => r.by, minor: true }
	];
</script>

{#snippet name(r: Row)}
	<a href={rooted(`/admin/imports/${r.id}`)}>{r.name}</a>
	<small class="second">{kindName(r.kind)}{r.needs_approval ? `. ${r.needs_approval}` : ''}</small>
{/snippet}
{#snippet state(r: Row)}<Badge tone={stateOf(r).tone} text={stateOf(r).name} />{/snippet}

<Title
	title="Imports"
	says={waiting > 0
		? `${waiting === 1 ? 'One import waits' : `${waiting} imports wait`} for a yes.`
		: undefined}
	lead="flo first says what a file would change. One mistake stops all of it, so nothing is half imported."
/>
<section class="t-panel" aria-label="Import a file">
	<h2>Import a file</h2>
	<Upload />
</section>
<Listing
	title="Past imports"
	ask={imports}
	{cols}
	key={(r) => String(r.id)}
	nothing="Nothing was imported yet."
/>
<p class="kept">
	An import stays in this list for {kept.time ?? 'as long as the audit keeps its entries'}. flo
	keeps the file and the plan of the newest 20 of each source and kind. A plan that nobody applied
	ends after 30 days.
</p>

<style>
	section {
		margin-bottom: 20px;
		padding: 14px 16px 16px;
		border-radius: min(var(--radius-small), 8px);
	}
	.kept {
		margin: 12px 0 0;
		color: var(--ink-secondary);
		text-wrap: pretty;
	}
	h2 {
		margin: 0 0 12px;
		font: 600 15px/20px var(--font-body);
		letter-spacing: 0;
	}
</style>
