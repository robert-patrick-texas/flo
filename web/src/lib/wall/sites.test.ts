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
	peak: p95,
	business_p95: p95,
	minutes_over_80: 0,
	minutes_over_95: 0
});
const use = (id: number, into: Schema['UseOneWay'], out: Schema['UseOneWay']) =>
	({ site: { kind: 'site', id: String(id), name: '' }, in: into, out }) as Schema['CircuitUse'];
const answer = (trends: Record<number, (number | null)[]>, silent: { id: number; to?: string }[]) =>
	({
		rows: Object.entries(trends).map(([id, trend]) => ({ key: [{ id, name: '' }], trend })),
		info: {
			coverage: {
				silent: silent.map((s) => ({ site: { id: String(s.id) }, ...(s.to ? { to: s.to } : {}) }))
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
		expect(cellsOf([site(101, { routers: 0 })], undefined, [])[0]?.says).toBe('No router');
	});
	it('stands in the order in which people count', () => {
		const codes = ['S100', 'S10', 'DC1', 'S2'].map((code, i) => site(101 + i, { code }));
		expect(cellsOf(codes, undefined, []).map((c) => c.code)).toEqual(['DC1', 'S2', 'S10', 'S100']);
	});
	it('is silent only when a router stopped and nothing new is there', () => {
		const state = (trend: (number | null)[], silent: { id: number; to?: string }[]) =>
			cellsOf([site(101)], answer({ 101: trend }, silent), [use(101, way(990), way(1))])[0]?.state;
		expect(state([1, null], [{ id: 101 }])).toBe('silent');
		expect(state([1, 2], [{ id: 101 }])).toBe('full');
		expect(state([1, null], [{ id: 101, to: '2026-12-26T14:00:00Z' }])).toBe('full');
		expect(state([1, null], [{ id: 102 }])).toBe('full');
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
	it('says that all is well only when every site was measured', () => {
		expect(headlineOf(cells('fine', 'fine'))).toBe('All 2 sites are well');
		expect(headlineOf(cells('fine', 'unknown'))).toBe('No circuit is full, 1 site not measured');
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
