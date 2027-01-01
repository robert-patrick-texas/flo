<script lang="ts">
	/** Who started what: a few figures to narrow by. */
	import { amount, type Measure, type Value } from '../format.ts';
	import { STARTED } from '../state/names.svelte.ts';
	import { isOff } from './pick.ts';

	export interface Starter {
		/** near, far or unknown: the value of the field initiator. */
		id: string;
		/** undefined: this direction was not asked for, and has no column. */
		in: Value;
		out: Value;
	}
	interface Props {
		rows: readonly Starter[];
		measure?: Measure;
		/** "at the site", or "by this address" or "here" where the selection is no site. */
		where?: string;
		picked?: readonly string[];
		onpick?: (id: string, dir: 'in' | 'out') => void;
	}
	let {
		rows,
		measure = 'bits_per_second',
		where = 'at the site',
		picked = [],
		onpick
	}: Props = $props();
	const top = $derived(Math.max(1e-9, ...rows.flatMap((r) => [r.in ?? 0, r.out ?? 0])));
	const names = $derived<Record<string, string>>({ ...STARTED, near: `Started ${where}` });
	const DIRS = [
		['in', '↑ Inbound'],
		['out', '↓ Outbound']
	] as const;
	const dirs = $derived(DIRS.filter(([d]) => rows.some((r) => r[d] !== undefined)));
</script>

<table>
	<caption class="sr-only">Who started what</caption>
	<thead>
		<tr>
			<td></td>{#each dirs as [d, name] (d)}<th scope="col">{name}</th>{/each}
		</tr>
	</thead>
	<tbody>
		{#each rows as r (r.id)}
			<tr class={{ off: isOff(picked, r.id) }}>
				<th scope="row">{names[r.id] ?? r.id}</th>
				{#each dirs as [d, name] (d)}
					{const v = $derived(r[d])}
					<td>
						<button disabled={!onpick} onclick={() => onpick?.(r.id, d)}>
							<em class="sr-only">
								{names[r.id]}, {name.slice(2).toLowerCase()}:
							</em>{#if v == null}<small>no data</small>{:else}{const a = $derived(
									amount(v, measure)
								)}<span>
									{a.n} <small>{a.u}</small>
								</span><i class={{ stripe: d === 'out' }} style:width="{(v / top) * 100}%"></i>{/if}
						</button>
					</td>
				{/each}
			</tr>
		{/each}
	</tbody>
</table>

<style>
	table {
		width: auto;
		background: none;
		border-collapse: collapse;
		font-size: 13px;
	}
	th,
	td {
		border: 0;
		padding: 0;
		background: none;
		text-align: left;
		font-weight: 400;
		color: var(--ink-secondary);
		white-space: nowrap;
	}
	thead th {
		font-size: 12px;
		padding: 0 0 2px 10px;
	}
	tbody th {
		padding-right: 8px;
	}
	button {
		display: block;
		width: 132px;
		min-height: var(--touch);
		padding: 5px 10px 0;
		border: 0;
		border-radius: 4px;
		background: none;
		text-align: left;
		color: var(--ink);
	}
	button:hover:enabled {
		background: var(--tint);
	}
	.off :is(th, button) {
		color: var(--ink-muted);
	}
	.off i {
		opacity: 0.4;
	}
	span {
		font-size: 17px;
		font-weight: 600;
		font-variant-numeric: tabular-nums;
		line-height: 22px;
	}
	small {
		font-size: 12.5px;
		font-weight: 400;
		color: var(--ink-muted);
	}
	i {
		display: block;
		height: 6px;
		margin: 3px 0 5px;
		--c: var(--flow-in);
		background: var(--c);
		border-radius: 0 2px 2px 0;
		transition: width 220ms var(--ease);
	}
	@media (max-width: 760px) {
		table,
		button {
			width: 100%;
		}
		tbody th {
			white-space: normal;
			width: 84px;
		}
	}
</style>
