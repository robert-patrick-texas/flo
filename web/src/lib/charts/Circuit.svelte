<script lang="ts">
	/**
	 * One circuit against its rate, each way. The bar is the 95th percentile, the tall mark the peak, and the end of the
	 * track the rate. In and out are never added up: each way has the whole rate for itself.
	 */
	import { percent, words, type Value } from '../format.ts';
	import { load, SIGN } from './circuit.ts';

	interface Props {
		name: string;
		href?: string;
		/** "Main circuit, 1.00 Gbps" */
		detail?: string;
		/** null: nobody has said how fast it is. */
		rate: number | null;
		in: { p95: Value; peak: Value };
		out: { p95: Value; peak: Value };
		/** "Over 80% for 40 minutes" */
		full?: string;
	}
	let { name, href, detail, rate, in: up, out: down, full }: Props = $props();
	const rows = $derived([
		{ name: '↑ In', stripe: false, ...up },
		{ name: '↓ Out', stripe: true, ...down }
	]);
	const share = $derived((v: Value): number | null => (rate && v != null ? v / rate : null));
	const worst = $derived(load(Math.max(share(up.p95) ?? 0, share(down.p95) ?? 0)));
	const wide = (s: number): string => `${Math.min(100, s * 100)}%`;
</script>

{#snippet figure(s: number | null)}
	{#if s === null}<span class="none">no data</span>{:else}{const l = $derived(load(s))}<span
			class={l}
		>
			{#if SIGN[l]}<span aria-hidden="true">{SIGN[l]}&nbsp;</span>{/if}{percent(s)}
		</span>{/if}
{/snippet}

<div class="circuit">
	<div class="who">
		{#if href}<a {href}>{name}</a>{:else}<b>{name}</b>{/if}
		{#if detail}<small>{detail}</small>{/if}
	</div>
	{#if rate}
		<div class="bars">
			{#each rows as r (r.name)}
				{const p95 = $derived(share(r.p95))}
				{const peak = $derived(share(r.peak))}
				<span class="dir">{r.name}</span>
				<span
					class="track"
					role="img"
					aria-label="{r.name.slice(2)}: 95th percentile {p95 === null
						? 'not known'
						: percent(p95)}, peak {peak === null ? 'not known' : percent(peak)} of {words(rate)}"
				>
					{#if p95 !== null}<i class={{ stripe: r.stripe }} style:width={wide(p95)}></i>{/if}
					{#if peak !== null}<em class={load(peak)} style:left={wide(peak)}></em>{/if}
				</span>
				<span class="p95">{@render figure(p95)}</span>
				<span class="peak">{@render figure(peak)}</span>
			{/each}
		</div>
	{:else}
		<p class="norate">
			The rate of this circuit is not known: {words(up.p95)} in, {words(down.p95)} out.
		</p>
	{/if}
	{#if full}<div class={['full-for', worst]}>{full}</div>{/if}
</div>

<style>
	.circuit {
		display: grid;
		grid-template-columns: 150px minmax(0, 1fr) 104px;
		gap: 4px 20px;
		align-items: center;
		padding: 11px 0;
	}
	.circuit + :global(.circuit) {
		border-top: 1px solid var(--border);
	}
	.who {
		font-size: 13px;
		line-height: 18px;
		overflow: hidden;
		text-overflow: ellipsis;
	}
	small {
		display: block;
		color: var(--ink-muted);
		font-size: 12px;
	}
	.who a {
		font-weight: 600;
		text-decoration: none;
	}
	.bars {
		display: grid;
		grid-template-columns: 38px minmax(0, 1fr) 52px 60px;
		gap: 5px 10px;
		align-items: center;
		font-size: 12.5px;
		line-height: 16px;
		font-variant-numeric: tabular-nums;
	}
	.dir,
	.peak {
		color: var(--ink-secondary);
	}
	.p95,
	.peak {
		text-align: right;
	}
	.p95 {
		font-weight: 600;
	}
	.none {
		color: var(--ink-muted);
		font-weight: 400;
	}
	.nearly {
		color: var(--ink-warning);
		font-weight: 600;
	}
	.full {
		color: var(--ink-error);
		font-weight: 600;
	}
	.track {
		position: relative;
		height: 9px;
		background: color-mix(in srgb, var(--ink) 8%, transparent);
		border-radius: 2px;
	}
	.track::after {
		content: '';
		position: absolute;
		right: 0;
		top: -3px;
		bottom: -3px;
		border-left: 2px solid var(--ink-muted);
	}
	em {
		position: absolute;
		top: -3px;
		bottom: -3px;
		width: 2px;
		background: var(--ink);
	}
	em.full {
		width: 3px;
		background: var(--status-critical);
	}
	i {
		display: block;
		height: 100%;
		--c: var(--flow-in);
		background: var(--c);
		border-radius: 0 2px 2px 0;
	}
	.full-for,
	.norate {
		margin: 0;
		font-size: 12.5px;
		line-height: 17px;
		color: var(--ink-secondary);
	}
	@media (max-width: 760px) {
		.circuit {
			grid-template-columns: minmax(0, 1fr);
		}
	}
</style>
