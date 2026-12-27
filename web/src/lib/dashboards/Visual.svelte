<script lang="ts">
	/** Draws the answer of a panel in its look. A click narrows the page, so every other panel follows. */
	import type { Answer } from '../ask/ask.ts';
	import Changed from '../charts/Changed.svelte';
	import HeatTable from '../charts/HeatTable.svelte';
	import RankBars from '../charts/RankBars.svelte';
	import { flowsOf, type Item } from '../charts/sankey.ts';
	import Sankey from '../charts/Sankey.svelte';
	import {
		grid,
		idOf,
		PLAIN,
		ranked,
		restOf,
		restWords,
		short,
		type Grid
	} from '../charts/series.ts';
	import Waffle from '../charts/Waffle.svelte';
	import { covered, plural, whole, words } from '../format.ts';
	import Said from '../frame/Said.svelte';
	import { pageAt } from '../entity/open.ts';
	import { focus } from '../state/focus.svelte.ts';
	import { learn } from '../state/names.svelte.ts';
	import { notices } from '../state/notices.svelte.ts';
	import NumbersTable from '../table/NumbersTable.svelte';
	import AreaView from './AreaView.svelte';
	import { brief, hostOnly } from './brief.ts';
	import { fieldName, pickField, type Look, type Panel } from './looks.ts';
	import MapView from './MapView.svelte';
	import NumberView from './NumberView.svelte';
	import { ofRows } from './numbers.ts';
	import { pickedRows, picksOf, rowPicks, rowsOf, toggled, type Pick } from './panels.ts';

	interface Props {
		panel: Panel;
		look: Look;
		answer: Answer;
		/** Its data is not as complete as that of the page. */
		gap?: boolean;
		zoom?: number;
	}
	let { panel, look, answer: a, gap = false, zoom = $bindable(1) }: Props = $props();
	/** More columns than this have no room for figures. */
	const DENSE = 12;
	let width = $state(900);
	let room = $state(0);
	const small = $derived(width < 560);
	const fields = $derived(a.columns);
	const rows = $derived(look.kind === 'ranking' ? rowsOf(a) : []);
	const chosen = $derived((f: string): string[] => (f === '' ? [] : focus.picked(f)));
	const one = $derived(fields.length === 1 ? pickField(fields[0] ?? '') : undefined);

	function narrow(picks: Pick[]): void {
		if (picks.length === 0) return;
		for (const p of picks) if (p.name) learn(p.field, p.id, p.name);
		focus.set({ choices: toggled(focus.view.choices, picks) });
	}
	const pickRow = (id: string, name: string, add: boolean): void =>
		one ? focus.toggle(one, id, name, add) : narrow(rowPicks(a, id));
	const picked = $derived(pickedRows(rows, a, chosen));
	const href = $derived(one ? (id: string) => pageAt(one, id) : undefined);

	const heads = (keys: Grid['rows'], field = '') =>
		keys.map((k) => ({
			id: idOf(k),
			name: k.name,
			short: short(k.name),
			href: k.rest ? undefined : pageAt(field, k.id)
		}));
	const parts = $derived.by(() => {
		const rest = restOf(a);
		return [...ranked(a), ...(rest ? [rest] : [])].map((r) => ({
			id: r.id,
			name: r.name,
			value: whole(r, a.measure)
		}));
	});
	/** A small screen has room for two columns: the last ones. */
	const from = $derived(small && fields.length > 2 ? 1 : 0);
	/** A choice in the column that is left out cannot dim the others, so only its streams stay. */
	const seen = $derived.by((): Answer => {
		const only = from === 0 ? [] : chosen(pickField(fields[0] ?? '') ?? '');
		return only.length === 0
			? a
			: { ...a, rows: a.rows.filter((r) => only.includes(r.key[0]?.id ?? '')) };
	});
	/** The names at both ends have a fixed room, the left one less. The table has them whole. */
	const ROOM = [8, 12] as const;
	/** The left end of a small screen, which shows the short names. */
	const SMALL = 6;
	function shorten(column: Item[], end: 0 | 1): Item[] {
		if (small && end === 0) {
			const cut = brief(
				column.map((i) => i.short),
				SMALL
			);
			return column.map((i, n) => ({ ...i, short: cut[n] ?? i.short }));
		}
		if (small || fields.length < 3) return column;
		const isHost = fields.at(end === 0 ? 0 : -1)?.endsWith('host');
		const names = column.map((i) => (isHost ? hostOnly(i.name) : i.name));
		const cut = brief(names, ROOM[end]);
		return column.map((i, n) => ({ ...i, name: cut[n] ?? i.name }));
	}
	const flows = $derived.by(() => {
		if (look.id !== 'sankey') return null;
		const tables = fields.slice(from + 1).map((_, i) => grid(seen, from + i, from + i + 1));
		const app = fields.slice(from).indexOf('app');
		const f = flowsOf(tables, app);
		const last = f.cols.length - 1;
		f.cols = f.cols.map((c, i) => (i > 0 && i < last ? c : shorten(c, i === 0 ? 0 : 1)));
		// Without an application nothing has a color of its own.
		return app < 0 ? { ...f, links: f.links.map((l) => ({ ...l, slot: PLAIN })) } : f;
	});
	const items = $derived(
		fields.slice(from).flatMap((f, i) => chosen(pickField(f) ?? '').map((id) => `${i}:${id}`))
	);
	function pickItems(ids: string[]): void {
		const at = ids.map((i) => Number(i.split(':', 1)[0]) + from);
		narrow(
			picksOf(
				at.map((i) => fields[i] ?? ''),
				ids.map((i) => i.slice(i.indexOf(':') + 1))
			)
		);
	}
</script>

{#if gap}
	<!-- A small screen has no room for it beside the title. -->
	<p class="covered">{covered(a.info.coverage)}</p>
{/if}
{#if look.kind === 'ranking' && rows.length === 0 && a.rest.count > 0}
	<Said
		nothing="Nothing larger than {words(
			panel.query?.minimum ?? 0,
			'bytes'
		)}, in this period or the other one. {plural(a.rest.count, 'smaller row')} left out."
	/>
{:else if look.id === 'area'}
	<AreaView answer={a} {panel} />
{:else if look.visual === 'number'}
	<NumberView answer={a} look={look.id} />
{:else if look.id === 'bars'}
	<RankBars
		{rows}
		measure={a.measure}
		rest={restWords(a)}
		{picked}
		onpick={pickRow}
		{...href ? { href } : {}}
	/>
{:else if look.id === 'changed'}
	<Changed
		{rows}
		measure={a.measure}
		info={a.info}
		before={a.before}
		most={rows.length}
		{picked}
		onpick={pickRow}
		{...href ? { href } : {}}
	/>
{:else if look.id === 'table'}
	<NumbersTable numbers={ofRows(a)} caption={panel.title} />
{:else if look.id === 'waffle'}
	<Waffle
		{parts}
		measure={a.measure}
		{picked}
		onpick={(id, name) =>
			id === ''
				? notices.say(`${name} are several values. A ranking shows each of them.`)
				: pickRow(id, name, false)}
	/>
{:else if look.id === 'map'}
	<MapView answer={a} bind:zoom />
{:else if look.id === 'heatmap'}
	{const g = $derived(grid(a))}
	<HeatTable
		caption={panel.title}
		rowHead={g.cols.length > DENSE ? '' : fieldName(fields[0] ?? '')}
		dense={g.cols.length > DENSE}
		rows={heads(g.rows, fields[0])}
		cols={heads(g.cols)}
		value={g.value}
		measure={a.measure}
		picked={chosen(pickField(fields[1] ?? '') ?? '')}
		onpick={(row, col) => narrow(picksOf(fields, [row, col]))}
	/>
{:else if seen.rows.length === 0 && a.rows.length > 0}
	<Said nothing="What you chose is not among the largest here. A wider window shows all of them." />
{:else if flows}
	<div class="room" bind:clientHeight={room} bind:clientWidth={width}>
		{#if room > 0}
			<Sankey
				{flows}
				label={panel.title}
				heads={fields.slice(from).map(fieldName)}
				measure={a.measure}
				height={Math.max(200, room)}
				picked={items}
				onpick={pickItems}
			/>
		{/if}
	</div>
{/if}

<style>
	.covered {
		display: none;
		margin: 0 0 8px;
		color: var(--ink-warning);
		font-size: 12.5px;
	}
	@media (max-width: 760px) {
		.covered {
			display: block;
		}
	}
	.room {
		flex: 1 1 0;
		min-height: 200px;
		overflow: hidden;
	}
	@media (max-width: 1080px) {
		.room {
			flex-basis: 420px;
		}
	}
</style>
