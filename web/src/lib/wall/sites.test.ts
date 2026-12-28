import { describe, expect, it } from 'vitest';
import type { Schema } from '../api/client.ts';
import type { Answer } from '../ask/ask.ts';
import type { WallSite } from './data.ts';
import { cellsOf, headlineOf, sheetOf, type Cell, type State } from './sites.ts';

const site = (id: number, more: Partial<WallSite> = {}): WallSite => ({
	id,
	code: `S${String(id - 100).padStart(2, '0')}`,
	name: `Example site ${id - 100}`,
	kind: 'field',
	latitude: null,
	longitude: null,
	routers: 1,
	...more
});
const way = (p95: number | null, rate = 1000): Schema['UseOneWay'] => ({
	rate,
	p95,
	average: p95,
	peak: p95,
	business_p95: p95,
	minutes_over_80: 0
});
const use = (
	id: number,
	into: Schema['UseOneWay'],
	out: Schema['UseOneWay'],
	status: Schema['Coverage']['status'] = 'complete'
) =>
	({
		site: { kind: 'site', id: String(id), name: '' },
		in: into,
		out,
		coverage: { status }
	}) as Schema['CircuitUse'];
type Stop = { id: number; router?: number; from?: string; to?: string };
/** Six hours, to 15:00. */
const answer = (trends: Record<number, (number | null)[]>, silent: Stop[]) =>
	({
		rows: Object.entries(trends).map(([id, trend]) => ({ key: [{ id, name: '' }], trend })),
		info: {
			from: '2026-12-26T09:00:00Z',
			to: '2026-12-26T15:00:00Z',
			coverage: {
				silent: silent.map(({ id, router = 301, from = '11:00', to }) => ({
					site: { id: String(id) },
					router: { id: String(router) },
					from: `2026-12-26T${from}:00Z`,
					...(to ? { to: `2026-12-26T${to}:00Z` } : {})
				}))
			}
		}
	}) as unknown as Answer;

describe('the cell of a site', () => {
	it('has the fuller way of its fullest circuit', () => {
		const [cell] = cellsOf([site(101)], answer({ 101: [1, 2] }, []), [
			use(101, way(300), way(810)),
			use(101, way(500), way(null)),
			use(102, way(990), way(1))
		]);
		expect(cell).toMatchObject({ share: 0.81, state: 'nearly', says: '81%', trend: [1, 2] });
	});
	it('marks the figure that it shows: 94.6% is 95%, and full', () => {
		expect(cellsOf([site(101)], undefined, [use(101, way(946), way(1))])[0]?.state).toBe('full');
		expect(cellsOf([site(101)], undefined, [use(101, way(944), way(1))])[0]?.state).toBe('nearly');
	});
	it('never says 0 or fine for what nobody measured', () => {
		const none = { share: null, state: 'unknown', says: '' };
		expect(cellsOf([site(101)], undefined, undefined)[0]).toMatchObject(none);
		expect(cellsOf([site(101)], undefined, [use(101, way(null), way(null))])[0]).toMatchObject({
			...none,
			says: 'no data'
		});
		expect(cellsOf([site(101)], undefined, [use(101, way(5, 0), way(5, 0))])[0]).toMatchObject({
			...none,
			says: 'no data'
		});
		expect(cellsOf([site(101, { routers: 0 })], undefined, [])[0]?.says).toBe('Not counted');
	});
	it('says that a site has no circuit only when flo knows the circuits of every site', () => {
		const cell = (uses: Schema['CircuitUse'][] | undefined, whole = true) =>
			cellsOf([site(101)], undefined, uses, whole)[0];
		const other = use(102, way(1), way(1));
		expect(cell([other])).toMatchObject({ share: null, state: 'fine', says: 'No circuit' });
		// The selection of the wall left circuits out, one circuit ends nowhere yet, or no circuit is known.
		const none = { state: 'unknown', says: 'no data' };
		expect(cell([other], false)).toMatchObject(none);
		expect(cell([other, use(0, way(1), way(1))])).toMatchObject(none);
		expect(cell(undefined)).toMatchObject({ state: 'unknown', says: '' });
		const silent = answer({}, [{ id: 101 }]);
		expect(cellsOf([site(101)], silent, [other])[0]?.state).toBe('silent');
		expect(cellsOf([site(101, { routers: 2 })], silent, [other])[0]?.state).toBe('gaps');
		const two = cellsOf([site(101), site(102)], undefined, [other]);
		expect(headlineOf(two)).toBe('All 2 sites are well');
	});
	it('stands in the order in which people count', () => {
		const codes = ['S100', 'S10', 'DC1', 'S2'].map((code, i) => site(101 + i, { code }));
		expect(cellsOf(codes, undefined, []).map((c) => c.code)).toEqual(['DC1', 'S2', 'S10', 'S100']);
	});
	const trend = [5, 5, 0, 0, 0, 0];
	const one = (silent: Stop[], routers = 1, uses = [use(101, way(400), way(1))]) =>
		cellsOf(
			[site(101, { routers }), site(102)],
			answer({ 101: trend, 102: trend }, silent),
			uses
		)[0];
	it('is silent when all routers that count it have stopped, also while other sites report', () => {
		expect(one([{ id: 101 }])).toMatchObject({ state: 'silent', says: 'Silent' });
		expect(one([{ id: 101, router: 301 }], 2)).toMatchObject({ state: 'gaps', says: '40%' });
		expect(
			one(
				[
					{ id: 101, router: 301 },
					{ id: 101, router: 302 }
				],
				2
			)?.state
		).toBe('silent');
		expect(one([{ id: 101, to: '14:00' }])?.state).toBe('fine');
		expect(one([{ id: 102 }])?.state).toBe('fine');
		// The limit of the answer can cut the row of a site. That says nothing of its routers.
		const [cut] = cellsOf([site(101, { routers: 2 })], answer({}, [{ id: 101 }]), undefined);
		expect(cut?.state).toBe('unknown');
	});
	it('goes by the routers of the gateway when it lies behind a firewall', () => {
		const vpn = site(110, { counted_by: [401] });
		const of = (silent: Stop[]) => cellsOf([vpn], answer({ 110: trend }, silent), undefined)[0];
		expect(of([{ id: 201, router: 401 }])).toMatchObject({ state: 'silent', says: 'Silent' });
		expect(of([{ id: 201, router: 402 }])?.state).not.toBe('silent'); // the hub there counts nothing of it
		expect(of([{ id: 201, router: 401 }])?.trend).toEqual([5, 5, null, null, null, null]);
	});
	it('draws no zero for the time in which nothing counted it', () => {
		expect(one([{ id: 101 }])?.trend).toEqual([5, 5, null, null, null, null]);
		expect(one([{ id: 101, to: '13:00' }])?.trend).toEqual([5, 5, null, null, 0, 0]);
		expect(one([{ id: 101, from: '14:50' }])?.trend).toEqual([5, 5, 0, 0, 0, null]);
		expect(one([{ id: 101, from: '09:10', to: '09:20' }])?.trend).toEqual(trend);
		expect(one([{ id: 101 }], 2)?.trend).toEqual(trend);
	});
	it('is fine only when every way of every circuit was measured, and no data is missing', () => {
		const low = way(100);
		const state = (...uses: Schema['CircuitUse'][]) => one([], 1, uses);
		expect(state(use(101, low, low), use(101, low, low))?.state).toBe('fine');
		expect(state(use(101, low, low), use(101, way(null), way(null)))).toMatchObject({
			state: 'unknown',
			says: '10%'
		});
		expect(state(use(101, low, way(5, 0)))?.state).toBe('unknown');
		expect(state(use(101, low, low, 'incomplete'))).toMatchObject({ state: 'gaps', says: '10%' });
		expect(state(use(101, way(990), way(null), 'incomplete'))?.state).toBe('full');
	});
});

const cells = (...states: State[]): Cell[] =>
	states.map((state, i) => ({
		id: String(i),
		code: `S${i + 1}`,
		name: '',
		share: state === 'unknown' ? null : i / 100,
		state,
		trend: [],
		says: ''
	}));

describe('the headline', () => {
	it('names what is worst', () => {
		expect(headlineOf(cells('full', 'fine', 'full', 'silent', 'nearly'))).toBe(
			'S1 and S3 are full'
		);
		expect(headlineOf(cells('full', 'full', 'full'))).toBe('S1, S2 and S3 are full');
		expect(headlineOf(cells('full', 'full', 'full', 'full'))).toBe('4 sites are full');
		expect(headlineOf(cells('silent', 'nearly'))).toBe('S1 is silent');
		expect(headlineOf(cells('fine', 'nearly'))).toBe('S2 is nearly full');
	});
	it('says that all is well only when every site was measured, and no data is missing', () => {
		expect(headlineOf(cells('fine', 'fine'))).toBe('All 2 sites are well');
		expect(headlineOf(cells('fine', 'unknown', 'gaps'))).toBe('1 site not fully measured');
		expect(headlineOf(cells('fine', 'gaps'))).toBe('No circuit seen nearly full');
		expect(headlineOf(cells('unknown', 'unknown'))).toBe('2 sites, no circuit measured');
		expect(headlineOf([])).toBe('No site yet');
	});
});

describe('the sheet', () => {
	const room = { w: 1144, h: 463 };
	it('keeps the places while all fit, and fills the room', () => {
		const list = cells(
			...Array.from({ length: 80 }, (_, i): State => (i === 70 ? 'full' : 'fine'))
		);
		const s = sheetOf(list, room, 3);
		expect(s.pages).toBe(1);
		expect(s.cells.map((c) => c.id)).toEqual(list.map((c) => c.id));
		expect(s.columns * s.rows).toBeGreaterThanOrEqual(80);
		expect((s.rows - 1) * s.columns).toBeLessThan(80);
	});
	it('turns pages when there are too many, the worst first, and leaves nobody out', () => {
		const list = cells(
			...Array.from({ length: 250 }, (_, i): State => (i === 200 ? 'full' : 'fine'))
		);
		const { pages } = sheetOf(list, room, 0);
		expect(pages).toBeGreaterThan(1);
		expect(sheetOf(list, room, 0).cells[0]?.id).toBe('200');
		const seen = Array.from({ length: pages }, (_, i) => sheetOf(list, room, i).cells).flat();
		expect(new Set(seen.map((c) => c.id)).size).toBe(250);
		expect(seen.length).toBe(250);
		expect(sheetOf(list, room, pages).cells[0]?.id).toBe('200');
	});
	it('is never empty of columns, also in a very small window', () => {
		expect(sheetOf(cells('fine'), { w: 10, h: 10 }, 0)).toMatchObject({ columns: 1, rows: 1 });
	});
});
