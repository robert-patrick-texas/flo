import { expect, test } from 'vitest';
import type { Answer } from '../ask/ask.ts';
import { chipText } from '../state/names.svelte.ts';
import type { Choice, Term } from '../state/terms.ts';
import { fieldName, pickField, withChange, type Panel } from './looks.ts';
import * as panels from './panels.ts';

const site: Term = { field: 'site', op: 'is', values: ['114'] };
const app: Term = { field: 'app', op: 'is', values: ['106'] };
const internet: Term = { field: 'far.scope', values: ['internet'] };
const now = { selection: [site, app], direction: 'in' as const, time: { last: '1h' } };
const panel = (query: object, more: Partial<Panel> = {}): Panel =>
	({
		id: 'p1',
		title: 'A',
		visual: 'bars',
		width: 6,
		height: 5,
		query: {
			view: 'counted',
			kind: 'ranking',
			time: { last: '24h' },
			group_by: ['near.site'],
			...query
		},
		...more
	}) as Panel;

test('a panel follows the page, and keeps its own terms beside those', () => {
	const q = panels.questionOf(panel({ selection: [internet] }), now)!;
	// The chart about sites keeps every site: it dims those that are not chosen.
	expect(q.selection).toEqual([internet, app]);
	expect(q.time).toEqual({ last: '1h' });
	expect(q.direction).toBe('in');
});

test('a panel that cannot show the choice is asked for it', () => {
	const ask = (visual: Panel['visual'], query: object) =>
		panels.questionOf(panel({ group_by: ['near.site', 'app'], ...query }, { visual }), now)!
			.selection;
	expect(ask('table', {})).toEqual([site, app]);
	// A heatmap dims its columns, and has no mark for a row.
	expect(ask('heatmap', { kind: 'cross' })).toEqual([site]);
	expect(ask('bars', {})).toEqual([]);
	const host: Term = { field: 'host', op: 'is', values: ['192.0.2.1'] };
	const count = panel(
		{ group_by: ['near.host'], measure: 'hosts', limit: 1 },
		{ visual: 'number' }
	);
	expect(panels.questionOf(count, { ...now, selection: [host] })!.selection).toEqual([host]);
});

test('what was excluded stays out of the chart that is about it', () => {
	const not: Term = { field: 'site', op: 'not', values: ['101'] };
	expect(panels.questionOf(panel({}), { ...now, selection: [not] })!.selection).toEqual([not]);
});

test('a panel with a focus of its own does not hear the page', () => {
	const q = panels.questionOf(
		panel({ selection: [internet], direction: 'out' }, { own_focus: true }),
		now
	)!;
	expect(q.selection).toEqual([internet]);
	expect(q.time).toEqual({ last: '24h' });
	expect(q.direction).toBe('out');
});

test('a router in the selection turns the question to what that router saw', () => {
	const router: Term = { field: 'router', op: 'is', values: ['301'] };
	expect(panels.questionOf(panel({}), { ...now, selection: [router] })!.view).toBe('interface');
	expect(panels.questionOf(panel({}), now, { typed: [router] })!.view).toBe('interface');
	expect(panels.questionOf(panel({}), now)!.view).toBe('counted');
});

test('squares are about a whole, and no site is cut from the map', () => {
	const ask = (visual: Panel['visual']) =>
		panels.questionOf(panel({ limit: 9 }, { visual }), now)!.limit;
	expect(ask('waffle')).toBe(3);
	expect(ask('map')).toBe(500);
});

test('a click makes a term without the near end, but a group keeps its end', () => {
	expect(pickField('near.site')).toBe('site');
	expect(pickField('far.site')).toBe('far.site');
	expect(pickField('near.group')).toBe('near.group');
	expect(pickField('data_center')).toBeUndefined();
	expect(pickField('gateway')).toBeUndefined();
});

const row = (...ids: [string, string, number?][]) => ({
	key: ids.map(([id, name, slot]) => ({ id, name, ...(slot ? { slot } : {}) })),
	in: 2,
	out: 1
});
const answer = {
	measure: 'bytes',
	columns: ['near.site', 'app'],
	total: row(),
	rows: [
		row(['101', 'S01, north'], ['106', 'Backup', 6]),
		row(['102', 'S02'], ['1', 'Unclassified'])
	],
	rest: { count: 0, row: { key: [], in: 0, out: 0 } },
	info: {}
} as unknown as Answer;

test('a row by site and application has both names, the color of its application, and two terms', () => {
	const rows = panels.rowsOf(answer);
	expect(rows.map((r) => [r.name, r.slot])).toEqual([
		['S01, north, Backup', 6],
		['S02, Unclassified', 0]
	]);
	expect(panels.rowPicks(answer, rows[0]!.id)).toEqual([
		{ field: 'site', id: '101', name: 'S01, north' },
		{ field: 'app', id: '106', name: 'Backup' }
	]);
	const picked = (f: string) => (f === 'site' ? ['102'] : []);
	expect(panels.pickedRows(rows, answer, picked)).toEqual([rows[1]!.id]);
	expect(panels.pickedRows(rows, answer, () => [])).toEqual([]);
});

test('the same click again takes both terms away, and the others stay', () => {
	const other: Choice = { term: internet };
	const picks = [
		{ field: 'site', id: '101' },
		{ field: 'app', id: '106' }
	];
	const once = panels.toggled([other, { term: site }], picks);
	expect(once.map((c) => c.term.values)).toEqual([['internet'], ['101'], ['106']]);
	expect(panels.toggled(once, picks)).toEqual([other]);
});

test('a chart that joins a dashboard leaves the selection of its page behind', () => {
	const router: Term = { field: 'router', op: 'is', values: ['301'] };
	const q = { view: 'interface' as const, kind: 'ranking' as const, time: {}, group_by: ['app'] };
	// Without the router nothing says which interfaces are meant, and the API refuses that.
	expect(panels.without({ ...q, selection: [router, internet] }, [router])).toMatchObject({
		view: 'counted',
		selection: [internet]
	});
	expect(panels.without({ ...q, selection: [router] }, []).view).toBe('interface');
	const hubs = { ...q, group_by: ['near.site', 'data_center'] };
	expect(panels.without(hubs, []).view).toBe('interface');
});

test('a chart keeps the terms of its own panel when the page has the same ones', () => {
	const p = panel({ selection: [internet] });
	const page = [{ ...internet, op: 'is' as const }, app];
	const q = panels.markOwn(panels.questionOf(p, { ...now, selection: page })!, p);
	expect(panels.without(q, page).selection).toEqual([internet]);
	expect(JSON.parse(JSON.stringify(q))).toEqual(panels.questionOf(p, { ...now, selection: page }));
});

test('a panel whose router goes is about counted traffic again', () => {
	const router: Term = { field: 'router', op: 'is', values: ['301'] };
	const p = panel({ view: 'interface', selection: [router, internet] });
	expect(withChange(p, { selection: [internet] }).query).toMatchObject({
		view: 'counted',
		selection: [internet]
	});
	expect(withChange(p, { selection: [router] }).query?.view).toBe('interface');
});

test('a field has the name of the chip that a click on it makes', () => {
	for (const f of ['near.site', 'far.as', 'group', 'near.group', 'far.site_kind'])
		expect(fieldName(f)).toBe(chipText({ field: pickField(f)!, values: ['1'] }).kind);
});

test('a new panel gets an ID that no other has', () => {
	expect(panels.freshId([])).toBe('p1');
	expect(panels.freshId([{ id: 'p2' }, { id: 'p10' }, { id: 'mine' }])).toBe('p11');
});

test('two selections are the same whatever their order, and another end is another selection', () => {
	const a = { selection: [site, app], time: { last: '1h' } };
	expect(
		panels.sameFocus(a, {
			selection: [app, { ...site, op: 'is' }],
			direction: 'both',
			time: { last: '1h' }
		})
	).toBe(true);
	expect(panels.sameFocus(a, { ...a, time: { last: '2h' } })).toBe(false);
	expect(panels.sameFocus(a, { ...a, selection: [{ ...site, field: 'far.site' }, app] })).toBe(
		false
	);
	const exact = (z: string) => ({
		time: { from: `2026-12-26T10:00:00${z}`, to: `2026-12-26T11:00:00${z}` }
	});
	expect(panels.sameFocus(exact('Z'), exact('.000Z'))).toBe(true);
});

test('a stored text is the same selection as the terms that it means', () => {
	const stored = { search: 'site S14', time: { last: '1h' } };
	const terms = { selection: [site], direction: 'both' as const, time: { last: '1h' } };
	expect(panels.sameFocus(panels.resolved(stored, [site]), terms)).toBe(true);
	expect(panels.sameFocus(panels.resolved(stored, []), terms)).toBe(false);
});

test('a panel says what it is narrowed to, its own period, and what is missing in it', () => {
	expect(panels.noteOf(panel({}))).toBeUndefined();
	expect(panels.noteOf(panel({ selection: [internet] }))).toBe('internet');
	expect(panels.noteOf(panel({}, { own_focus: true }))).toBe('last 24 hours');
	const info = { coverage: { status: 'incomplete', share: 0.9 } } as unknown as Answer['info'];
	expect(panels.noteOf(panel({ selection: [internet] }), info)).toBe('internet, 90.0% covered');
});

test('a list of sites has all of the traffic of each, also in a panel of before, and parts of a whole never', () => {
	const ask = (query: object, more: Partial<Panel> = {}) =>
		panels.questionOf(panel(query, more), { time: { last: '1h' } });
	expect(ask({})?.both_ends).toBe(true);
	expect(ask({ group_by: ['near.host'] }, { visual: 'table' })?.both_ends).toBe(true);
	expect(ask({ group_by: ['near.server'] })?.both_ends).toBe(true);
	expect(ask({}, { visual: 'map' })?.both_ends).toBe(true);
	const without: [object, Partial<Panel>][] = [
		[{}, { visual: 'waffle' }],
		// Somebody stored it with the option: the shares still add up.
		[{ both_ends: true }, { visual: 'waffle' }],
		[{ kind: 'series' }, { visual: 'area' }],
		[{ kind: 'cross', group_by: ['near.site', 'app'] }, { visual: 'heatmap' }],
		[{ order: 'change', compare: { with: 'previous' } }, { visual: 'table' }],
		[{ group_by: ['near.host'], measure: 'hosts', limit: 1 }, { visual: 'number' }],
		[{ group_by: ['near.site', 'app'] }, {}],
		[{ group_by: ['far.site'] }, {}]
	];
	for (const [query, more] of without) {
		const q = ask(query, more);
		expect(q, JSON.stringify([query, more])).not.toBeNull();
		expect(q, JSON.stringify([query, more])).not.toHaveProperty('both_ends');
	}
	// The sentence below the rows takes the place of one or two of them.
	expect(ask({})!.limit).toBeLessThan(ask({ group_by: ['app'] })!.limit!);
});
