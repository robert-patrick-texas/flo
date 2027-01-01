<script lang="ts">
	/** Main beside backup, one row for each site. Each line stays apart: a pair can look half empty while one of its circuits is full. */
	import Load from '#lib/charts/Load.svelte';
	import { percent } from '#lib/format.ts';
	import { pageOf } from '#lib/entity/open.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import DataTable, { type Col } from '#lib/table/DataTable.svelte';
	import { fullness, type Pair, type Use } from './use.ts';

	let { rows }: { rows: readonly Pair[] } = $props();
	/** From here on the backup does the work of a main circuit. */
	const MUCH = 0.5;
	const cols: Col<Pair>[] = [
		{ id: 'site', name: 'Site', cell: site, sort: (p) => p.site.name },
		{ id: 'main', name: 'Main', cell: main, sort: (p) => most(p.main) },
		{ id: 'backup', name: 'Backup', cell: backup, sort: (p) => most(p.backup) },
		{ id: 'share', name: 'On the backup', cell: share, sort: (p) => p.share, right: true }
	];
	const most = (list: readonly Use[]): number =>
		Math.max(-1, ...list.map((u) => fullness(u)?.share ?? -1));
</script>

{#snippet site(p: Pair)}
	<a href={pageOf(p.site)}>{p.site.name}</a>{p.internet ? ', to the Internet' : ''}
{/snippet}
{#snippet lines(list: readonly Use[])}
	{#each list as u (u.circuit.id)}
		{const f = $derived(fullness(u))}
		<div>
			<button onclick={() => focus.toggle('circuit', String(u.circuit.id), u.circuit.name)}>
				{u.circuit.name}
			</button>
			{#if f}<Load share={f.share} /> {f.dir}{:else}<span class="none">not known</span>{/if}
		</div>
	{/each}
{/snippet}
{#snippet main(p: Pair)}{@render lines(p.main)}{/snippet}
{#snippet backup(p: Pair)}{@render lines(p.backup)}{/snippet}
{#snippet share(p: Pair)}
	{#if p.share === null}<span class="none">not known</span>
	{:else if p.share >= MUCH}<b><span aria-hidden="true">◆&nbsp;</span>{percent(p.share)}</b>
	{:else}{percent(p.share)}{/if}
{/snippet}

<DataTable caption="Main and backup" {cols} {rows} key={(p) => p.key} height={380} order="-share" />
<p>
	Beside each circuit: its usual high load against its rate, in the direction that is fuller. On the
	backup: its part of the traffic of both.
</p>

<style>
	button {
		padding: 0;
		border: 0;
		background: none;
		color: var(--ink-link);
		font: inherit;
		text-align: left;
		cursor: pointer;
		min-height: max(24px, var(--touch));
	}
	button:hover {
		text-decoration: underline;
	}
	div {
		font-variant-numeric: tabular-nums;
	}
	b {
		color: var(--ink-attention);
	}
	p {
		margin: 10px 0 0;
		color: var(--ink-secondary);
		font-size: 12.5px;
	}
	.none {
		color: var(--ink-muted);
	}
</style>
