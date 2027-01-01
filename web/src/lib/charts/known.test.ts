import { expect, test } from 'vitest';
import type { Schema } from '../api/client.ts';
import { absent, absentSite, isNothing, type Seen } from './known.ts';
import { grid } from './series.ts';

const FROM = '2026-12-26T14:00:00Z';
const site = (id: string) => ({ kind: 'site', id, name: `S${id}` });
const silence = (router: string, at: string) => ({
	router: { kind: 'router', id: router, name: `r${router}` },
	site: site(at),
	from: FROM
});
const key = (id: string, rest = false): Schema['Key'] => ({
	id,
	name: id,
	...(rest ? { rest } : {})
});

interface Case {
	columns: string[];
	silent?: Schema['Silence'][];
	status?: Schema['Coverage']['status'];
	view?: Schema['Query']['view'];
	only?: 'in' | 'out';
	seconds?: number;
	share?: number;
	notes?: string[];
	selection?: Schema['Term'][];
}
function seen({ columns, silent = [silence('301', '101')], ...more }: Case): Seen {
	const seconds = more.seconds ?? 3600;
	const coverage = {
		status: more.status ?? 'incomplete',
		share: more.share ?? 0.9,
		lost: 0,
		silent,
		notes: more.notes ?? []
	};
	const total = {
		key: [],
		in: 10,
		out: 10,
		...(more.only ? { [more.only === 'in' ? 'out' : 'in']: undefined } : {})
	};
	return {
		measure: 'bits_per_second',
		columns,
		total,
		rows: [],
		rest: { count: 0, row: { key: [], in: 0, out: 0 } },
		info: {
			from: FROM,
			to: '2026-12-26T15:00:00Z',
			seconds_in: seconds,
			seconds_out: seconds,
			coverage
		},
		asked: { view: more.view ?? 'counted', selection: more.selection ?? [] }
	} as unknown as Seen;
}
/** Whether a cell without a row is 0. */
const zero = (c: Case, ...ids: (string | Schema['Key'])[]): boolean =>
	isNothing(seen(c), c.columns)(...ids.map((k) => (typeof k === 'string' ? key(k) : k)));

test('from site to site, only the router of the sender counts', () => {
	const columns = ['src.site', 'dst.site'];
	expect(zero({ columns }, '101', '102')).toBe(false);
	expect(zero({ columns }, '102', '101')).toBe(true);
	expect(zero({ columns }, '102', '103')).toBe(true);
	// Which router counts what comes from outside, or from the sites that were cut, the cell does not say.
	expect(zero({ columns }, '1', '102')).toBe(false);
	expect(zero({ columns }, key('', true), '102')).toBe(false);
	expect(zero({ columns, silent: [] }, '1', '102')).toBe(true);
});

test('near and far: out counts at the near end, and in at the far one', () => {
	const columns = ['near.site', 'far.site'];
	expect(zero({ columns }, '101', '201')).toBe(false);
	expect(zero({ columns }, '102', '101')).toBe(false);
	expect(zero({ columns }, '102', '201')).toBe(true);
	expect(zero({ columns, only: 'out' }, '102', '101')).toBe(true);
	expect(zero({ columns, only: 'in' }, '101', '201')).toBe(true);
	expect(zero({ columns: ['far.site', 'near.site'] }, 'far.site:201', '102')).toBe(true);
	expect(zero({ columns: ['far.site', 'near.site'] }, 'far.site:101', '102')).toBe(false);
	expect(zero({ columns: ['far.site', 'near.site'] }, 'far.provider:1301', '102')).toBe(false);
});

test('a cell that names one end or none can hold what any silent router missed', () => {
	expect(zero({ columns: ['near.site', 'app'] }, '102', '106')).toBe(false);
	expect(zero({ columns: ['near.site', 'app'], only: 'out' }, '102', '106')).toBe(true);
	expect(zero({ columns: ['near.site', 'app'], only: 'out' }, '101', '106')).toBe(false);
	expect(zero({ columns: ['near.group', 'group'] }, '101', '102')).toBe(false);
	expect(
		zero({ columns: ['near.group', 'group'], status: 'complete', silent: [] }, '101', '102')
	).toBe(true);
});

test('a router, and the data center on the way, say who counted', () => {
	expect(zero({ columns: ['router', 'app'] }, '301', '106')).toBe(false);
	expect(zero({ columns: ['router', 'app'] }, '302', '106')).toBe(true);
	expect(zero({ columns: ['router', 'app'] }, key('', true), '106')).toBe(false);
	const columns = ['near.site', 'data_center'];
	expect(zero({ columns, view: 'interface', silent: [silence('311', '201')] }, '101', '201')).toBe(
		false
	);
	expect(zero({ columns, view: 'interface', silent: [silence('311', '201')] }, '101', '202')).toBe(
		true
	);
	// Seen from a router, the sites at the ends did not count.
	expect(zero({ columns: ['src.site', 'dst.site'], view: 'interface' }, '102', '103')).toBe(false);
});

test('where nothing was measured for a time, no cell is 0', () => {
	const columns = ['src.site', 'dst.site'];
	expect(zero({ columns, silent: [], seconds: 3540 }, '102', '103')).toBe(false);
	expect(zero({ columns, silent: [], status: 'none' }, '102', '103')).toBe(false);
	const many = Array.from({ length: 200 }, (_, i) => silence(String(i), '101'));
	expect(zero({ columns, silent: many }, '102', '103')).toBe(false);
});

test('a site that the selection makes the far one was silent, and only a note says so', () => {
	const columns = ['src.site', 'dst.site'];
	const notes = ['What S105 sent from December 26, 12:00 to 13:00 is missing.'];
	const is = (field: string, ...values: string[]) => ({ field, op: 'is' as const, values });
	const far = (...selection: Schema['Term'][]): Case => ({
		columns,
		silent: [],
		notes,
		selection
	});
	for (const term of [
		is('region', '101'),
		is('organization', '102'),
		is('host', '198.18.1.10'),
		is('near.label', '101'),
		is('src.site', '101')
	])
		expect(zero(far(term), '105', '102'), term.field).toBe(false);
	// The routers of a chosen site itself are all in the list.
	expect(zero(far(is('site', '101', '102')), '105', '102')).toBe(false);
	expect(zero(far(is('site', '101', '102')), '102', '101')).toBe(true);
	expect(zero(far(is('site', '101', '102'), is('region', '101')), '102', '101')).toBe(false);
	expect(zero({ ...far(is('site', '102')), silent: [silence('302', '102')] }, '102', '9')).toBe(
		false
	);
	expect(zero({ ...far(is('region', '1')), silent: [silence('302', '102')] }, '105', '102')).toBe(
		false
	);
	expect(zero({ ...far(is('region', '1')), columns: ['router', 'app'] }, '305', '106')).toBe(false);
	// Without a place the list has every site. Without a note nothing but lost records is missing.
	for (const term of [
		is('app', '106'),
		is('far.site', '201'),
		{ ...is('site', '9'), op: 'not' as const }
	])
		expect(zero(far(term), '102', '101'), term.field).toBe(true);
	expect(zero({ ...far(is('region', '101')), notes: [] }, '105', '102')).toBe(true);
	expect(
		zero({ ...far(is('region', '101'), is('router', '301')), view: 'interface' }, '105', '102')
	).toBe(true);
});

test('a table has null in the row of the silent site, and 0 in the others', () => {
	const a = seen({ columns: ['src.site', 'dst.site'] });
	const row = (from: string, to: string, v: number) => ({
		key: [key(from), key(to)],
		in: 0,
		out: v
	});
	a.rows = [row('101', '102', 9), row('102', '102', 5), row('103', '103', 4)];
	const g = grid(a);
	expect(g.rows.map((k) => k.id)).toEqual(['101', '102', '103']);
	expect(g.cols.map((k) => k.id)).toEqual(['102', '103']);
	expect(g.value).toEqual([
		[9, null],
		[5, 0],
		[0, 4]
	]);
});

test('where little is missing, a cell without a row is none seen, but for what was silent', () => {
	const cell = (c: Case, ...ids: string[]) => absent(seen(c), c.columns)(...ids.map((k) => key(k)));
	const networks = { columns: ['app', 'far.site'], share: 0.999 };
	expect(cell(networks, '106', 'far.site:102')).toBeUndefined();
	expect(cell(networks, '106', 'far.provider:1301')).toBeUndefined();
	// Of these flo is sure. They look as the others do, and a heatmap has no two signs for one thing.
	const sure = { columns: ['src.site', 'dst.site'], share: 0.999 };
	expect(cell(sure, '102', '103')).toBeUndefined();
	expect(cell(sure, '1', '103')).toBeUndefined();
	expect(cell(sure, '101', '103')).toBeNull();
	expect(cell(networks, '106', 'far.site:101')).toBeNull();
	// The number of an application can be that of the silent site.
	expect(cell(networks, '101', 'far.site:102')).toBeUndefined();
	expect(cell({ columns: ['router', 'app'], share: 0.999 }, '301', '106')).toBeNull();
	expect(cell({ ...networks, share: 0.98 }, '106', 'far.site:102')).toBeNull();
	expect(cell({ ...networks, status: 'complete', silent: [] }, '106', 'far.site:102')).toBe(0);
	// An hour can be outside the period.
	expect(cell({ columns: ['weekday', 'hour'], share: 0.999 }, '1', '9')).toBeNull();
});

test('a site without a row on the map', () => {
	const site = (c: Partial<Case>, cut = 0) => {
		const a = seen({ columns: ['near.site'], ...c });
		a.rest.count = cut;
		return absentSite(a);
	};
	expect(site({ share: 0.999 })('102')).toBeUndefined();
	expect(site({ share: 0.999 })('101')).toBeNull();
	expect(site({ share: 0.999 }, 3)('102')).toBeNull();
	expect(site({ share: 0.9 })('102')).toBeNull();
	expect(site({ status: 'complete', silent: [] })('102')).toBe(0);
});
