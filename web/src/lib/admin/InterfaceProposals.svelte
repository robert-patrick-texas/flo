<script lang="ts">
	/**
	 * Where flo proposes to measure the traffic of some interfaces. An admin confirms all or some, or turns them down: flo changes nothing
	 * by itself. Without any proposal, and while nobody knows, there is nothing here.
	 */
	import type { Schema } from '../api/client.ts';
	import { count, plural } from '../format.ts';
	import DataTable, { type Col } from '../table/DataTable.svelte';
	import InterfaceConfirm from './InterfaceConfirm.svelte';
	import { measuredName, MOST_MEASURED } from './measured.ts';
	import { Picks } from './picks.ts';
	import { ROLES } from './words.ts';

	type Row = Schema['MeasuredProposal'];
	interface Props {
		proposals: readonly Row[];
		/** They are of several routers. */
		router?: boolean;
		/** The page has said already why. */
		said?: boolean;
	}
	let { proposals, router = false, said = false }: Props = $props();
	const idOf = (p: Row): number => Number(p.interface.id);
	/** One request says one way of measuring, so each way has its own table. */
	const ways = $derived(
		(['leaving', 'arriving'] as const).flatMap((way) => {
			const rows = proposals.filter((p) => p.propose === way);
			return rows.length > 0 ? [{ way, rows }] : [];
		})
	);
	const chosen = new Picks();
	let choosing = $state(false);
	let asking = $state.raw<{ rows: readonly Row[]; dismiss: boolean } | null>(null);
	const some = $derived((rows: readonly Row[]) => rows.filter((p) => chosen.has(idOf(p))));
	const cols: Col<Row>[] = $derived([
		...(choosing ? [{ id: 'pick', name: 'Choose', cell: pick }] : []),
		{ id: 'interface', name: 'Interface', cell: name },
		{ id: 'role', name: 'Role', text: (p: Row) => ROLES[p.role].name },
		{ id: 'propose', name: 'flo proposes', text: (p: Row) => measuredName(p.propose) },
		{
			id: 'records',
			name: 'Records in the past hour',
			text: (p: Row) => count(p.leaving + p.arriving),
			right: true,
			minor: true
		}
	]);
	const close = (): void => void (asking = null);
	function done(): void {
		chosen.clear();
		choosing = false;
	}
</script>

{#snippet pick(p: Row)}<input
		type="checkbox"
		aria-label="Choose {p.router.name} {p.interface.name}"
		checked={chosen.has(idOf(p))}
		onchange={() => chosen.toggle(idOf(p))}
	/>{/snippet}
{#snippet name(p: Row)}
	{p.interface.name}
	{#if router}<small class="second">{p.router.name}, {p.site.name}</small>{/if}
{/snippet}

{#each ways as { way, rows } (way)}
	{const picked = $derived(some(rows))}
	{const many = $derived(rows.slice(0, MOST_MEASURED))}
	{#if !said}<p>{rows[0]?.why}</p>{/if}
	<DataTable
		caption="flo proposes: {measuredName(way)}"
		{cols}
		{rows}
		key={(p) => p.interface.id}
		height={320}
	/>
	<div class="acts">
		{#if choosing}
			<button
				type="button"
				class="control"
				aria-disabled={picked.length === 0}
				onclick={() => picked.length > 0 && (asking = { rows: picked, dismiss: false })}
			>
				Confirm {picked.length}
			</button>
			<button
				type="button"
				class="control"
				aria-disabled={picked.length === 0}
				onclick={() => picked.length > 0 && (asking = { rows: picked, dismiss: true })}
			>
				Turn down {picked.length}
			</button>
			<button type="button" class="quiet" onclick={done}>Cancel</button>
		{:else}
			<button
				type="button"
				class="t-primary main"
				onclick={() => (asking = { rows: many, dismiss: false })}
			>
				{rows.length === 1
					? 'Confirm it'
					: `Confirm ${many.length < rows.length ? 'the first' : 'all'} ${many.length}`}
			</button>
			<button type="button" class="control" onclick={() => (choosing = true)}>Choose</button>
		{/if}
		<span class="sr-only" role="status">
			{choosing ? `${plural(picked.length, 'interface')} chosen` : ''}
		</span>
	</div>
{/each}
{#if asking}<InterfaceConfirm {...asking} onclose={close} onsaved={done} />{/if}

<style>
	p {
		margin: 0 0 8px;
		color: var(--ink-secondary);
	}
	.acts {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 8px;
		margin-top: 10px;
	}
	.main {
		height: max(34px, var(--touch));
		padding: 0 14px;
		border-radius: var(--corner);
		font-weight: 600;
	}
</style>
