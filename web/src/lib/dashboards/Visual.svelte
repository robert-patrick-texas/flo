<script lang="ts">
	/** Draws the answer of a panel in its look. A click narrows the page, so every other panel follows. */
	import type { Answer } from '../ask/ask.ts';
	import { hostOnly } from '../charts/brief.ts';
	import Changed from '../charts/Changed.svelte';
	import HeatTable from '../charts/HeatTable.svelte';
	import RankBars from '../charts/RankBars.svelte';
	import Sankey from '../charts/Sankey.svelte';
	import { grid, ranked, restWords } from '../charts/series.ts';
	import Waffle from '../charts/Waffle.svelte';
	import { covered, plural, words } from '../format.ts';
	import Said from '../frame/Said.svelte';
	import { slight } from '../frame/states.ts';
	import { pageAt } from '../entity/open.ts';
	import type { Reach } from '../explore/reach.ts';
	import { focus } from '../state/focus.svelte.ts';
	import { learn } from '../state/names.svelte.ts';
	import { notices } from '../state/notices.svelte.ts';
	import NumbersTable from '../table/NumbersTable.svelte';
	import AreaView from './AreaView.svelte';
	import { DENSE, headsOf, NARROW, sharesOf, streamsOf } from './draw.ts';
	import { fieldName, isClock, pickField, type Look, type Panel } from './looks.ts';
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
		/** What else it knows less than the page, in words. */
		reach?: Reach;
		zoom?: number;
	}
	let { panel, look, answer: a, gap = false, reach, zoom = $bindable(1) }: Props = $props();
	/** "Explain these numbers" has the others. */
	const SHOWN = 2;
	const less = $derived(
		[reach?.since && `${reach.since}.`, ...(reach?.lines.slice(0, SHOWN) ?? [])]
			.filter(Boolean)
			.join(' ')
	);
	let width = $state(900);
	let room = $state(0);
	const small = $derived(width < NARROW);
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

	const from = $derived(small && fields.length > 2 ? 1 : 0);
	/** A choice in the column that is left out cannot dim the others, so only its streams stay. */
	const seen = $derived.by((): Answer => {
		const only = from === 0 ? [] : chosen(pickField(fields[0] ?? '') ?? '');
		return only.length === 0
			? a
			: { ...a, rows: a.rows.filter((r) => only.includes(r.key[0]?.id ?? '')) };
	});
	const flows = $derived.by(() => {
		if (look.id !== 'sankey') return null;
		const f = streamsOf(seen, from);
		const cols = f.cols.map((c, i) =>
			fields[from + i]?.endsWith('host') ? c.map((x) => ({ ...x, name: hostOnly(x.name) })) : c
		);
		return { ...f, cols };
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

{#if less}<p class={['less', { mild: !reach?.since && slight(a.info) }]}>{less}</p>{/if}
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
		parts={sharesOf(a, ranked(a))}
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
		even={fields.every(isClock)}
		rows={headsOf(g.rows, (id) => pageAt(fields[0] ?? '', id))}
		cols={headsOf(g.cols, () => undefined)}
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
	p {
		margin: 0 0 8px;
		color: var(--ink-warning);
		font-size: 12.5px;
	}
	.mild {
		color: var(--ink-secondary);
	}
	.covered {
		display: none;
	}
	/* A low panel has room for its number first. */
	.less:has(~ :global(.number)) {
		order: 1;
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
