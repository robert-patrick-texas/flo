<script lang="ts">
	/** The five figures of each way side by side, and what the gap between the counters and the flows means. */
	import type { Schema } from '../api/client.ts';
	import Load from '../charts/Load.svelte';
	import { count, percent } from '../format.ts';
	import { explained, means, rateOf, said, share, type Five } from './five.ts';

	let { page }: { page: Schema['InterfacePage'] } = $props();
	const ways = $derived([
		{ name: '↑ In', of: page.in, stripe: false },
		{ name: '↓ Out', of: page.out, stripe: true }
	]);
	const wide = (n: number | null): string => `${Math.min(100, (n ?? 0) * 100)}%`;
	/** The counters can cover less than the period, and then the figures are of that part. */
	const part = $derived(
		page.counter_share !== null && page.counter_share < 0.995
			? `, for ${percent(page.counter_share)} of the time`
			: ''
	);
	const figures = (f: Five): { name: string; value: string; note?: string }[] => [
		{ name: 'Rate of the circuit', value: said(f.circuit_rate) },
		{ name: 'Speed of the port', value: said(f.port_speed) },
		{ name: 'Measured', value: said(f.measured), note: `mean, by its counters${part}` },
		{ name: 'Explained by flows', value: explained(f), note: 'with framing added' },
		{ name: '95th percentile', value: said(f.p95), note: `of ${means(page.p95_step)}${part}` }
	];
</script>

{#each ways as w (w.name)}
	<section aria-label={w.name.slice(2)}>
		<h3>{w.name}</h3>
		<dl>
			{#each figures(w.of) as f (f.name)}
				<div>
					<dt>{f.name}</dt>
					<dd>
						<b class={{ none: f.value === 'not known' }}>{f.value}</b>
						{#if f.note}<small>{f.note}</small>{/if}
					</dd>
				</div>
			{/each}
		</dl>
		{#if rateOf(w.of)}
			{const p95 = $derived(share(w.of.p95, w.of))}
			{const mean = $derived(share(w.of.measured, w.of))}
			<div class="against">
				<span class="track" aria-hidden="true">
					<i class={{ stripe: w.stripe }} style:width={wide(p95)}></i>
					{#if mean !== null}<em style:left={wide(mean)}></em>{/if}
				</span>
				<span>
					{#if p95 === null}not known{:else}<Load share={p95} />{/if} of the {w.of.circuit_rate
						? 'circuit'
						: 'port'}
				</span>
			</div>
		{/if}
	</section>
{/each}
<p>{page.note}</p>
<p>
	{#if page.errors === null && page.drops === null}Nobody reads its counters of errors and lost
		packets.
	{:else}
		{page.errors === null ? 'Errors not known' : `${count(page.errors)} errors`}, {page.drops ===
		null
			? 'lost packets not known'
			: `${count(page.drops)} packets lost here`}, both ways together.
	{/if}
	{#if !page.from_counters}The 95th percentile is from the flows, so the line carries a little more.{/if}
	{#if page.vakr_url}<a href={page.vakr_url}>Open it in vakr</a>{/if}
</p>

<style>
	section + section {
		margin-top: 12px;
		padding-top: 12px;
		border-top: 1px solid var(--border);
	}
	h3 {
		margin: 0 0 6px;
		font: 600 14px/20px var(--font-body);
	}
	dl {
		display: grid;
		grid-template-columns: repeat(5, minmax(0, 1fr));
		gap: 8px 16px;
		margin: 0;
	}
	dt {
		color: var(--ink-muted);
		font-size: 12.5px;
	}
	dd {
		margin: 0;
	}
	dd b {
		display: block;
		font-size: 21px;
		font-weight: 650;
		line-height: 28px;
		letter-spacing: -0.01em;
		font-variant-numeric: tabular-nums;
	}
	dd b.none {
		color: var(--ink-muted);
		font-size: 15px;
		font-weight: 400;
	}
	small {
		color: var(--ink-muted);
		font-size: 12px;
	}
	.against {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto;
		align-items: center;
		gap: 12px;
		margin-top: 8px;
		font-size: 12.5px;
	}
	.track {
		position: relative;
		height: 10px;
		background: color-mix(in srgb, var(--ink) 8%, transparent);
		border-radius: 2px;
	}
	i {
		display: block;
		height: 100%;
		--c: var(--flow-in);
		background: var(--c);
		border-radius: 0 2px 2px 0;
	}
	em {
		position: absolute;
		top: -3px;
		bottom: -3px;
		width: 2px;
		background: var(--ink);
	}
	p {
		margin: 12px 0 0;
		color: var(--ink-secondary);
		font-size: 13px;
	}
	p + p {
		margin-top: 4px;
		color: var(--ink-muted);
		font-size: 12.5px;
	}
	@media (max-width: 760px) {
		dl {
			grid-template-columns: repeat(2, minmax(0, 1fr));
		}
	}
</style>
