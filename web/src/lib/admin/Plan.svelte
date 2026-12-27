<script lang="ts">
	/** What an import would change: the numbers, the mistakes with their lines, the edits it would replace, and each change. */
	import type { Schema } from '../api/client.ts';
	import Effect from '../define/Effect.svelte';
	import { count, plural } from '../format.ts';
	import DataTable, { type Col } from '../table/DataTable.svelte';
	import { changed } from './imports.ts';
	import { numbered } from './lists.ts';
	import Tiles from './Tiles.svelte';

	let { plan }: { plan: Schema['ImportPlan'] } = $props();
	type Row = Schema['ImportRow'] & { n: number };
	type Mistake = Schema['FieldProblem'] & { n: number };
	const WORD: Record<Row['change'], string> = {
		added: '+ New',
		changed: '± Changed',
		removed: '− Removed'
	};
	const tiles = $derived([
		{ name: 'New', value: count(plan.added) },
		{ name: 'Changed', value: count(plan.changed) },
		{
			name: 'Removed',
			value: count(plan.removed),
			tone: plan.removed > 0 ? ('attention' as const) : undefined
		},
		{ name: 'The same', value: count(plan.same) }
	]);
	const all = $derived(plan.added + plan.changed + plan.removed);
	const line = (n: number | undefined): string => (n === undefined ? '' : count(n));
	const mistakes: Col<Mistake>[] = [
		{ id: 'line', name: 'Line', text: (r) => line(r.line), sort: (r) => r.line, right: true },
		{ id: 'field', name: 'Column', text: (r) => r.field, sort: (r) => r.field },
		{ id: 'message', name: 'What is wrong', text: (r) => r.message }
	];
	const cols: Col<Row>[] = [
		{
			id: 'line',
			name: 'Line',
			text: (r) => line(r.line),
			sort: (r) => r.line,
			right: true,
			minor: true
		},
		{ id: 'change', name: 'Change', text: (r) => WORD[r.change], sort: (r) => r.change },
		{ id: 'object', name: 'What', text: (r) => r.object, sort: (r) => r.object },
		{ id: 'values', name: 'Values', cell: values }
	];
</script>

{#snippet values(r: Row)}{#each changed(r.before, r.after) as c (c)}<span>
			{c}
		</span>{/each}{/snippet}

{#if plan.mistakes.length > 0}
	<h2>
		{plural(plan.mistakes.length, 'mistake')}{plan.mistakes.length === 1000 ? ' or more' : ''}
	</h2>
	<p>Nothing of the file was taken. Correct the lines, then choose the file again.</p>
	<div class="t-panel">
		<DataTable
			caption="Mistakes"
			cols={mistakes}
			rows={numbered(plan.mistakes)}
			key={(r) => String(r.n)}
			height={420}
		/>
	</div>
{:else}
	<Tiles {tiles} />
	<div class="effect"><Effect effect={{ ...plan.effect, needs_approval: '' }} /></div>
	{#if plan.questions.length > 0}
		<h2>{plural(plan.questions.length, 'edit')} made in flo that the file would replace</h2>
		<ul>
			{#each plan.questions as q (q.id)}<li>
					<b>{q.object}</b>, {q.field}: now {q.winner_value || 'nothing'}, in the file {q.loser_value ||
						'nothing'}
				</li>{/each}
		</ul>
	{/if}
	<h2>Changes</h2>
	{#if all > plan.rows.length}<p>The first {count(plan.rows.length)} of {count(all)}.</p>{/if}
	<div class="t-panel">
		<DataTable
			caption="Changes"
			{cols}
			rows={numbered(plan.rows)}
			key={(r) => String(r.n)}
			height={520}
			nothing="This file changes nothing."
		/>
	</div>
{/if}

<style>
	.effect {
		margin-top: 12px;
	}
	.t-panel {
		padding: 4px 16px 12px;
		border-radius: min(var(--radius-small), 8px);
	}
	h2 {
		margin: 18px 0 6px;
		font: 600 15px/20px var(--font-body);
		letter-spacing: 0;
	}
	p {
		margin: 0 0 8px;
		color: var(--ink-secondary);
	}
	ul {
		max-height: 240px;
		margin: 0;
		padding-left: 18px;
		overflow: auto;
	}
	span {
		display: block;
	}
</style>
