import { expect, test } from 'vitest';
import shipped from '../../../../contract/dashboards.json' with { type: 'json' };
import {
	fieldsFor,
	kept,
	look,
	lookOf,
	LOOKS,
	looksFor,
	measuresFor,
	questionFor,
	withChange,
	withLook,
	type Panel
} from './looks.ts';
import { rowsIn, heightOf, COLUMNS } from './panels.ts';
import { placesOf } from './sketch.ts';

const all = [...shipped.built_in, ...shipped.templates] as unknown as {
	key: string;
	content: { panels: Panel[] };
}[];
const of = (query: object, more: Partial<Panel> = {}): Panel =>
	({
		id: 'p1',
		title: 'A',
		visual: 'bars',
		width: 6,
		height: 4,
		query: { view: 'counted', kind: 'ranking', time: { last: '1h' }, ...query },
		...more
	}) as Panel;

test('flo can draw every panel that it ships', () => {
	for (const board of all)
		for (const p of board.content.panels)
			expect(lookOf(p)?.id, `${board.key} ${p.id} ${p.title}`).toBeDefined();
});

test('a panel does not have the title of a chart of Explore that splits the other end in another way', () => {
	const titles = all.flatMap((b) => b.content.panels.map((p) => p.title));
	expect(titles).not.toContain('Where the other end is');
});

test('no shipped dashboard has a hole between its panels', () => {
	for (const board of all) {
		const places = placesOf(board.content.panels);
		const rows = Math.max(...places.map((p) => p.row + p.panel.height));
		const filled = board.content.panels.reduce((a, p) => a + p.width * p.height, 0);
		expect(filled, board.key).toBe(rows * COLUMNS);
	}
});

test('each look makes a question that the same look can draw', () => {
	for (const l of LOOKS) {
		const p = withLook(of({ group_by: ['app'], measure: 'hosts' }), l);
		expect(lookOf(p)?.id, l.id).toBe(l.id);
	}
});

test('going through every look and back keeps the panel in a look that fits', () => {
	let p = of({
		group_by: ['near.site', 'app'],
		selection: [{ field: 'far.scope', values: ['internet'] }]
	});
	for (const l of [...LOOKS, ...LOOKS.toReversed()]) {
		p = withLook(p, l);
		expect(lookOf(p)?.id).toBe(l.id);
		if (l.kind && p.query) {
			const n = p.query.group_by?.length ?? 0;
			expect(n).toBeGreaterThanOrEqual(l.least);
			expect(n).toBeLessThanOrEqual(l.most);
			expect(new Set(p.query.group_by ?? []).size).toBe(n);
		}
	}
});

test('a change of the look keeps what the panel is narrowed to', () => {
	const selection = [{ field: 'far.scope', values: ['internet'] }];
	const p = withLook(of({ group_by: ['app'], selection }, { own_focus: true }), look('area'));
	expect(p.query?.selection).toEqual(selection);
	expect(p.own_focus).toBe(true);
	expect(p.query?.group_by).toEqual(['app']);
});

test('what flo cannot draw is said, and not drawn as something else', () => {
	// Bars of a question over time would show a sum as a ranking.
	expect(lookOf(of({ kind: 'series', group_by: ['app'] }))).toBeUndefined();
	// A count of sites would count "outside" and "not known" as two of them.
	expect(lookOf(of({ group_by: ['near.site'], limit: 1 }, { visual: 'number' }))).toBeUndefined();
	expect(lookOf(of({ group_by: ['app'] }, { visual: 'map' }))).toBeUndefined();
	expect(lookOf(of({ group_by: ['site'] }, { visual: 'map' }))?.id).toBe('map');
});

test('different hosts are never offered where they would be added up', () => {
	for (const l of LOOKS)
		expect(
			measuresFor(l).some(([m]) => m === 'hosts'),
			l.id
		).toBe(l.id === 'bars' || l.id === 'table');
	const ask = (kind: 'series' | 'cross') =>
		looksFor({
			view: 'counted',
			kind,
			measure: 'hosts',
			time: {},
			group_by: ['near.site', 'app'].slice(0, kind === 'cross' ? 2 : 0)
		});
	expect(ask('cross')).toEqual([]);
	expect(ask('series').map((l) => l.id)).toEqual(['area', 'now']);
});

test('an hour of the day has no rate in time, so no small line and no chart over time is asked', () => {
	expect(questionFor(look('bars'), of({ group_by: ['hour'] }).query)?.trend).toBeUndefined();
	expect(questionFor(look('bars'), of({ group_by: ['app'] }).query)?.trend).toBe(true);
	expect(fieldsFor(look('area')).map(([f]) => f)).not.toContain('hour');
});

test('a chart of any page offers the looks that fit it, the closest first', () => {
	const ask = (q: object) => looksFor(of(q).query!).map((l) => l.id);
	expect(ask({ kind: 'series', group_by: ['app'] })).toEqual(['area']);
	expect(ask({ group_by: ['app'], order: 'change', compare: { with: 'day-before' } })[0]).toBe(
		'changed'
	);
	expect(ask({ group_by: ['near.site'] })).toEqual(['bars', 'table', 'waffle', 'map']);
	expect(ask({ kind: 'cross', group_by: ['near.site', 'app'] })).toEqual(['heatmap', 'sankey']);
	expect(ask({ kind: 'cross', group_by: ['a', 'b', 'c', 'd'] })).toEqual([]);
});

test('a higher panel has room for more rows, and a finger for fewer', () => {
	const bars = look('bars');
	expect(rowsIn(bars, heightOf(4))).toBeLessThan(rowsIn(bars, heightOf(6)));
	expect(rowsIn(bars, heightOf(4), true)).toBeLessThan(rowsIn(bars, heightOf(4)));
	expect(rowsIn(bars, heightOf(1))).toBe(1);
	expect(rowsIn(bars, 1e6)).toBe(200);
	// The sentence that says why a change is not sure takes two lines, and no row may be cut for it.
	expect(rowsIn(look('changed'), heightOf(6))).toBe(5);
});

test('a field that the form does not offer stays in the question', () => {
	const p = withLook(of({ group_by: ['far.port'] }), look('table'));
	expect(p.query?.group_by).toEqual(['far.port']);
	expect(withLook(of({ group_by: ['hour'] }), look('area')).query?.group_by).toBeUndefined();
});

test('tags overlap, so they are never drawn as parts of a whole', () => {
	expect(lookOf(of({ group_by: ['tag'] }, { visual: 'waffle' }))).toBeUndefined();
	expect(lookOf(of({ kind: 'series', group_by: ['tag'] }, { visual: 'area' }))).toBeUndefined();
	expect(lookOf(of({ group_by: ['tag'] }))?.id).toBe('bars');
});

test('a change in the form leaves the rest of the question as it was', () => {
	const own = { order: 'in', limit: 40, minimum: 5, step: 300 };
	const ranking = of({ ...own, group_by: ['app'], measure: 'bits_per_second', trend: true });
	expect(withChange(ranking, { measure: 'bytes' }).query).toEqual({
		...ranking.query,
		measure: 'bytes'
	});
	const changed = of(
		{ order: 'grew', compare: { with: 'previous' }, group_by: ['app'] },
		{ visual: 'table' }
	);
	expect(withChange(changed, { group_by: ['near.site'] }).query?.order).toBe('grew');
	const series = of({ kind: 'series', limit: 5, group_by: ['app'] }, { visual: 'area' });
	expect(withChange(series, { group_by: ['near.site'] }).query?.limit).toBe(5);
	expect(withChange(series, { group_by: [] }).query).not.toHaveProperty('group_by');
});

test('what does not go with a change follows it, and comes back', () => {
	const bars = of({ group_by: ['app'], measure: 'bytes', trend: true });
	const hours = withChange(bars, { group_by: ['hour'] });
	expect(hours.query).not.toHaveProperty('trend');
	expect(withChange(hours, { group_by: ['app'] }).query?.trend).toBe(true);
	const cells = of(
		{ kind: 'cross', limit: 10, group_by: ['near.site', 'app'] },
		{ visual: 'heatmap' }
	);
	const clock = withChange(cells, { group_by: ['near.site', 'hour'] });
	expect(clock.query?.limit).toBe(24);
	expect(withChange(clock, { group_by: ['near.site', 'app'] }).query?.limit).toBe(8);
	expect(withChange(cells, { measure: 'bytes' }).query?.limit).toBe(10);
});

test('the number of hosts by server is not offered, because flo does not know it', () => {
	const measures = measuresFor(look('bars'), ['near.server']).map(([m]) => m);
	expect(measures).toContain('bytes');
	expect(measures).not.toContain('hosts');
	expect(fieldsFor(look('bars')).find(([f]) => f === 'near.server')?.[1]).toBe('Server');
});

test('a chart that goes on a dashboard leaves it to the look how its rows count', () => {
	const query = { ...of({ group_by: ['near.site'] }).query!, both_ends: true };
	for (const id of ['bars', 'waffle'] as const)
		expect(kept(look(id), query)).not.toHaveProperty('both_ends');
	expect(query.both_ends).toBe(true);
});
