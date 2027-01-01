<script lang="ts">
	/** One row for each connection: outside and inside beside each other, whether they fit, and its tunnels with their shares. */
	import type { Schema } from '#lib/api/client.ts';
	import Acts from '#lib/admin/Acts.svelte';
	import { endOf, kindName, otherEnd, short, type Connection } from '#lib/admin/connections.ts';
	import { pageOf } from '#lib/entity/open.ts';
	import { phone } from '#lib/explore/screen.ts';
	import { count, plural, words } from '#lib/format.ts';
	import DataTable, { type Col } from '#lib/table/DataTable.svelte';
	import { at } from '#lib/time.ts';
	import { FITS, isKnown, nameOf, rateOf, shareWords, type Row } from './tunnels.ts';

	interface Props {
		rows: readonly Row[];
		info: Schema['Info'];
		chosen: Row | undefined;
		onchoose: (id: number) => void;
		/** Missing: only admins change them. */
		onchange?: ((c: Connection) => void) | undefined;
		ondelete?: ((c: Connection) => void) | undefined;
	}
	let { rows, info, chosen, onchoose, onchange, ondelete }: Props = $props();
	const most = $derived(
		Math.max(
			1,
			...rows.flatMap((r) =>
				[rateOf(r.now.outside, info), rateOf(r.now.inside, info)].map((v) => v ?? 0)
			)
		)
	);
	const cols: Col<Row>[] = $derived([
		{ id: 'name', name: 'Connection', cell: name },
		{ id: 'outside', name: 'Outside', cell: outside, minor: true },
		{ id: 'inside', name: 'Inside', cell: inside, minor: true },
		{ id: 'rate', name: 'Average', cell: rates, minor: true },
		{ id: 'fit', name: 'Outside against inside', cell: fit },
		{ id: 'addresses', name: 'Addresses', cell: addresses, right: true, minor: true },
		...(onchange ? [{ id: 'do', name: 'Do', cell: acts, minor: true }] : [])
	]);
	const some = (list: readonly string[]): string =>
		list.length > 2
			? `${list.slice(0, 2).join(', ')} and ${list.length - 2} more`
			: list.join(', ');
</script>

{#snippet name(r: Row)}
	{const n = $derived(r.now.tunnels.length)}
	<div class="name">
		<button aria-pressed={chosen?.id === r.id} onclick={() => onchoose(r.id)}>
			{r.now.connection.name}
		</button>
		<small class="second">{kindName(r.now.kind)}{n > 1 ? `, ${plural(n, 'tunnel')}` : ''}</small>
		<!-- A phone has no room for the other columns. -->
		{#if phone.current && onchange}{@render acts(r)}{/if}
	</div>
{/snippet}

{#snippet outside(r: Row)}
	{const all = $derived(r.typed?.tunnels ?? [])}
	{const one = $derived(all[0])}
	<div class="side">
		{#if one}
			{all.length > 1 ? some(all.map(endOf)) : some(one.outside)}
			<small class="second">Other end: {otherEnd(one)}</small>
			{#if all.length > 1}{@render tunnels(r)}{/if}
		{/if}
	</div>
{/snippet}

{#snippet tunnels(r: Row)}
	<ul>
		{#each r.typed?.tunnels ?? [] as t (t.id)}
			{const now = $derived(r.now.tunnels.find((x) => x.tunnel === t.id))}
			{const share = $derived(now ? shareWords(now) : null)}
			<li>
				<span>{nameOf(t)}</span>
				<span>
					{share ??
						'not known'}{#if now && r.now.fit !== 'not-counted' && (share === '0%' || share === null)}
						<small>{now.last ? `last ${at(now.last)}` : 'never seen'}</small>
					{/if}
				</span>
			</li>
		{/each}
	</ul>
{/snippet}

{#snippet inside(r: Row)}
	{const c = $derived(r.typed)}
	<div class="side">
		{#if c}
			{some(c.inside.map(short)) || 'No addresses yet'}
			<small class="second">
				{#if c.site}<a href={pageOf(c.site)}>{c.site.name}</a>{/if}
				{c.hides ? 'It hides the people behind it' : ''}
			</small>
		{/if}
	</div>
{/snippet}

{#snippet bar(label: string, rate: number | null, own: boolean)}
	<span class="label">{label}</span>
	<span class="track">
		{#if rate !== null}<i class={{ own }} style:width="{(100 * rate) / most}%"></i>{/if}
	</span>
	<b>{rate === null ? 'not known' : words(rate)}</b>
{/snippet}
{#snippet rates(r: Row)}
	<div class="rates">
		{@render bar('Outside', rateOf(r.now.outside, info), false)}
		{@render bar('Inside', rateOf(r.now.inside, info), true)}
	</div>
{/snippet}

{#snippet fit(r: Row)}
	<div class="fit">
		{#if phone.current}{@render rates(r)}{/if}
		<strong class={{ good: r.now.fit === 'fits', bad: isKnown(r.now) && r.now.fit !== 'fits' }}>
			<span aria-hidden="true">{r.now.fit === 'fits' ? '✓' : isKnown(r.now) ? '▲' : '○'}</span>
			{FITS[r.now.fit]}
		</strong>
		<small class="second">{r.now.text} {r.now.next ?? ''}</small>
		{#each r.now.findings as f, i (i)}
			<strong class="bad"><span aria-hidden="true">▲</span> {f.text}</strong>
			{#if f.next}<small class="second">{f.next}</small>{/if}
		{/each}
		{#if phone.current && r.now.tunnels.length > 1}{@render tunnels(r)}{/if}
	</div>
{/snippet}

{#snippet addresses(r: Row)}{r.now.addresses === null
		? 'not known'
		: count(r.now.addresses)}{/snippet}

{#snippet acts(r: Row)}
	{const c = $derived(r.typed)}
	{#if c}<Acts
			name={c.name}
			{...onchange ? { onchange: () => onchange(c) } : {}}
			{...ondelete ? { ondelete: () => ondelete(c) } : {}}
		/>{/if}
{/snippet}

<DataTable
	caption="VPN and partners"
	{cols}
	{rows}
	key={(r) => String(r.id)}
	chosen={(r) => r.id === chosen?.id}
	nothing="No VPN and no partner yet. {onchange
		? 'Add one: its gateway outside, and what comes out inside.'
		: 'An admin adds them here.'}"
/>

<style>
	.name {
		min-width: 110px;
	}
	button {
		padding: 0;
		border: 0;
		background: none;
		color: var(--ink-link);
		font: inherit;
		text-align: left;
		text-decoration: underline;
		text-underline-offset: 2px;
		cursor: pointer;
	}
	[aria-pressed='true'] {
		font-weight: 600;
	}
	.side {
		min-width: 130px;
		max-width: 260px;
		overflow-wrap: anywhere;
	}
	ul {
		display: grid;
		gap: 4px;
		margin: 8px 0 0;
		padding: 0;
		font-size: 12.5px;
		list-style: none;
	}
	li {
		display: grid;
		grid-template-columns: minmax(80px, 1fr) auto;
		gap: 12px;
	}
	li span:last-child {
		text-align: right;
	}
	li small {
		display: block;
		color: var(--ink-muted);
	}
	.rates {
		display: grid;
		grid-template-columns: auto minmax(24px, 60px) auto;
		align-items: center;
		gap: 4px 8px;
		min-width: 150px;
		margin-bottom: 4px;
		font-variant-numeric: tabular-nums;
		white-space: nowrap;
	}
	.label {
		color: var(--ink-secondary);
		font-size: 12.5px;
	}
	.track {
		height: 9px;
	}
	i {
		display: block;
		height: 100%;
		min-width: 1px;
		border-radius: 0 2px 2px 0;
		background: var(--flow-out);
	}
	.own {
		background: var(--flow-in);
	}
	b {
		font-weight: 600;
		text-align: right;
	}
	.fit {
		min-width: 170px;
		max-width: 420px;
	}
	strong {
		display: block;
		font-weight: 600;
	}
	.second + strong {
		margin-top: 6px;
	}
	.good {
		color: var(--ink-good);
	}
	.bad {
		color: var(--ink-warning);
	}
	@media (max-width: 760px) {
		.rates {
			grid-template-columns: auto auto;
		}
		.track {
			display: none;
		}
	}
</style>
