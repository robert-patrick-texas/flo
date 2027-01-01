<script lang="ts">
	/**
	 * One direction: the routers in the order in which the traffic passed them. The way back runs from right to left, so that the
	 * near end stands at the left of both. A phone shows each way from top to bottom. Routers that share the traffic stand in one place.
	 */
	import type { Schema } from '#lib/api/client.ts';
	import { percent, words } from '#lib/format.ts';
	import { pageOf } from '#lib/entity/open.ts';
	import { UNSEEN } from '#lib/explore/ways.ts';
	import { marked, places } from './path.ts';

	interface Props {
		way: Schema['PathWay'];
		/** The same way by each gateway, to show in its place. Empty: there is only one, or no router at a firewall saw it. */
		gateways?: readonly Schema['PathGateway'][];
		/** The names of the ends, as the traffic went. */
		from: string;
		to: string;
		back?: boolean;
	}
	let { way, gateways, from, to, back = false }: Props = $props();
	const title = $derived(back ? '↑ In' : '↓ Out');
</script>

{#snippet routers(hops: readonly Schema['Hop'][])}
	<ol class={{ back }}>
		<li class="end">{from}</li>
		{#each places(hops) as place, i (i)}
			<li class="place">
				{#if place.length > 1}<span class="line">Side by side</span>{/if}
				{#each place as h, j (j)}
					<div class={['hop', { guess: !h.sure, only: h.only }]}>
						<a href={pageOf(h.router)}>{h.router.name}</a>
						<span class="line">{h.site.name}</span>
						<span class="line">
							{h.in_interface.name || 'not known'} to {h.out_interface.name || 'not known'}
						</span>
						<span class="amount">{words(h.bytes, 'bytes')}<small>{percent(h.share)}</small></span>
						<span class="track" aria-hidden="true">
							<i class={{ stripe: !back }} style:width="{h.share * 100}%"></i>
						</span>
						{#if h.only}<b>{h.little ? 'Mostly this way' : 'Only this way'}</b>{/if}
						{#if !h.sure}<em>Its place is a guess</em>{/if}
					</div>
				{/each}
			</li>
		{/each}
		<li class="end">{to}</li>
	</ol>
{/snippet}

<section aria-label="{back ? 'In' : 'Out'}: {from} to {to}{gateways ? ', by gateway' : ''}">
	<h3>{title}<small>{from} to {to}</small></h3>
	{#if gateways}
		{#each gateways as { gateway, share, bytes, hops } (gateway.id)}
			<h4>
				{gateway.id === UNSEEN ? 'Not seen at a firewall' : `By ${gateway.name}`}
				<small>{percent(share)}, {words(bytes, 'bytes')}</small>
			</h4>
			{@render routers(marked(hops, way.hops))}
		{:else}
			<p>
				{#if way.hops.length > 0}
					Not divided by gateway.
					<span data-not-in-picture>"The way each direction took" has its routers.</span>
				{:else}{way.inferred}{/if}
			</p>
		{/each}
	{:else}
		{#if way.hops.length > 0}{@render routers(way.hops)}{/if}
		<p>{way.inferred}</p>
	{/if}
</section>

<style>
	section + :global(section) {
		margin-top: 20px;
	}
	h3 {
		margin: 0 0 8px;
		font: 600 14px/20px var(--font-body);
	}
	h4 {
		margin: 16px 0 8px;
		font: 600 13px/20px var(--font-body);
	}
	small {
		margin-left: 8px;
		color: var(--ink-muted);
		font-weight: 400;
		font-size: 12.5px;
	}
	ol {
		display: flex;
		flex-wrap: wrap;
		gap: 12px 26px;
		margin: 0;
		padding: 0;
		list-style: none;
	}
	ol.back {
		flex-direction: row-reverse;
		justify-content: flex-end;
	}
	li {
		position: relative;
		align-self: center;
	}
	/* The arrow to the next place. */
	li:not(:last-child)::after {
		content: '→';
		position: absolute;
		top: 50%;
		left: 100%;
		width: 26px;
		color: var(--ink-secondary);
		text-align: center;
		transform: translateY(-50%);
	}
	.back li:not(:last-child)::after {
		content: '←';
		right: 100%;
		left: auto;
	}
	.end {
		padding: 6px 12px;
		border-radius: var(--corner);
		background: var(--tint);
		font-weight: 600;
		overflow-wrap: anywhere;
	}
	.place {
		display: grid;
		flex: 0 1 210px;
		gap: 6px;
		min-width: 170px;
	}
	.hop {
		display: grid;
		padding: 8px 12px 10px;
		border: 1px solid var(--edge-control);
		border-radius: var(--corner);
		font-size: 13px;
	}
	.guess {
		border-style: dashed;
	}
	.only {
		border-color: var(--edge-attention);
		background: var(--fill-attention);
	}
	a {
		font-weight: 600;
		overflow-wrap: anywhere;
	}
	.line {
		color: var(--ink-secondary);
		font-size: 12.5px;
	}
	.only .line,
	.only small {
		color: inherit;
	}
	.only {
		color: var(--ink-attention);
	}
	.only a {
		color: inherit;
	}
	.amount {
		margin-top: 4px;
		font-weight: 600;
		font-variant-numeric: tabular-nums;
	}
	.track {
		height: 6px;
		margin-top: 4px;
		border-radius: 2px;
		background: var(--tint);
	}
	.track i {
		--c: var(--flow-in);
		display: block;
		height: 100%;
		border-radius: 2px;
		background: var(--c);
	}
	b,
	em {
		margin-top: 6px;
		font-size: 12.5px;
	}
	p {
		max-width: 90ch;
		margin: 10px 0 0;
		color: var(--ink-secondary);
		font-size: 13px;
	}
	@media (max-width: 760px) {
		ol,
		ol.back {
			flex-direction: column;
			flex-wrap: nowrap;
			gap: 24px;
		}
		li {
			align-self: stretch;
		}
		.place {
			flex: none;
		}
		li:not(:last-child)::after,
		.back li:not(:last-child)::after {
			content: '↓';
			top: 100%;
			right: auto;
			left: 0;
			width: 100%;
			height: 24px;
			line-height: 24px;
			transform: none;
		}
	}
</style>
