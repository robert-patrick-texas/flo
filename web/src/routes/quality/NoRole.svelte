<script lang="ts">
	/** Interfaces that nobody gave a role. Their traffic is kept, and stands in no total until they have one. */
	import type { Schema } from '#lib/api/client.ts';
	import { ROLES } from '#lib/admin/words.ts';
	import { count, words } from '#lib/format.ts';
	import { pageOf } from '#lib/entity/open.ts';
	import { rooted } from '#lib/root.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import DataTable, { type Col } from '#lib/table/DataTable.svelte';

	interface Props {
		rows: readonly Schema['Interface'][];
		total: number;
		nothing?: string | undefined;
	}
	let { rows, total, nothing = 'Every interface has a role.' }: Props = $props();
	type Row = Schema['Interface'];
	const cols: Col<Row>[] = [
		{
			id: 'name',
			name: 'Interface',
			cell: name,
			sort: (r) => `${r.router.name} ${r.name}`
		},
		{ id: 'description', name: 'Description', text: (r) => r.description, minor: true },
		{ id: 'role', name: 'Suggested', cell: role },
		{
			id: 'bytes',
			name: 'Past day',
			text: (r) => words(r.bytes_day, 'bytes'),
			sort: (r) => r.bytes_day,
			right: true
		}
	];
</script>

{#snippet name(r: Row)}
	<a href={pageOf({ kind: 'interface', id: String(r.id) })}>{r.name}</a>
	<small class="second">{r.router.name}, {r.site.name}</small>
{/snippet}
{#snippet role(r: Row)}
	{#if r.suggested_role}{ROLES[r.suggested_role].name}<small class="second">
			{r.suggested_why}
		</small>{:else}Look at the router{/if}
{/snippet}

<DataTable
	caption="Interfaces with no role"
	{cols}
	{rows}
	key={(r) => String(r.id)}
	height={420}
	order="-bytes"
	{nothing}
/>
{#if rows.length > 0}
	<p>
		{#if total > rows.length}The {rows.length} busiest of {count(total)}.{/if}
		{#if session.may('admin')}<a href={rooted('/admin/interfaces?role=not-set')}>
				Give them a role
			</a>{/if}
	</p>
{/if}

<style>
	p {
		margin: 10px 0 0;
	}
</style>
