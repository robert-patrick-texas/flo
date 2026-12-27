import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import type { Panel } from '../dashboards/looks.ts';
import { GAP } from '../dashboards/panels.ts';
import {
	magnified,
	pagesOf,
	placeOf,
	unitOf,
	widened,
	type Box,
	type Page,
	type Size
} from './layout.ts';

type Board = { key: string; content: { panels: Panel[] } };
const shipped = JSON.parse(
	readFileSync(new URL('../../../../contract/dashboards.json', import.meta.url), 'utf8')
) as { built_in: Board[]; templates: Board[] };
const boards = [...shipped.built_in, ...shipped.templates];
const today = shipped.built_in[0]?.content.panels ?? [];

const panel = (id: string, more: Partial<Panel> = {}): Panel => ({
	id,
	title: id,
	visual: 'text',
	width: 6,
	height: 5,
	...more
});
const sankey = (limit?: number): Panel =>
	panel('s', {
		visual: 'sankey',
		width: 12,
		height: 7,
		query: {
			view: 'counted',
			kind: 'cross',
			time: { last: '24h' },
			group_by: ['near.site', 'app'],
			...(limit ? { limit } : {})
		}
	});

/** What is left of a screen under the header and above the footer. */
const ROOMS: Record<string, Size> = {
	'1080p and 4K': { w: 1144, h: 547 },
	upright: { w: 619, h: 1072 },
	wide: { w: 1556, h: 547 },
	desk: { w: 1384, h: 786 },
	phone: { w: 362, h: 730 }
};
const ids = (pages: readonly Page[]): string[][] =>
	pages.map((p) => p.boxes.map((b) => b.panel.id));
const inside = (b: Box, room: Size): boolean =>
	b.x > -0.01 && b.y > -0.01 && b.x + b.w < room.w + 0.01 && b.y + b.h < room.h + 0.01;
const apart = (a: Box, b: Box): boolean =>
	a.x + a.w + GAP <= b.x + 0.01 ||
	b.x + b.w + GAP <= a.x + 0.01 ||
	a.y + a.h + GAP <= b.y + 0.01 ||
	b.y + b.h + GAP <= a.y + 0.01;

describe('the unit of a screen', () => {
	it('grows with the screen, so that 1080p and 4K show the same', () => {
		expect(unitOf({ w: 1920, h: 1080 })).toBeCloseTo(1.6);
		expect(unitOf({ w: 3840, h: 2160 })).toBeCloseTo(3.2);
		expect(unitOf({ w: 1080, h: 1920 })).toBeCloseTo(1.6);
	});
	it('is never smaller than on a desk', () => {
		expect(unitOf({ w: 1000, h: 500 })).toBe(1);
		expect(unitOf({ w: 390, h: 844 })).toBe(1);
	});
});

describe('the pages of each dashboard that comes with flo', () => {
	for (const { key, content } of boards)
		for (const [name, room] of Object.entries(ROOMS))
			it(`${key}, ${name}`, () => {
				const pages = pagesOf(content.panels, room);
				for (const { boxes } of pages) {
					for (const b of boxes) expect(inside(b, room), b.panel.title).toBe(true);
					for (const [i, a] of boxes.entries())
						for (const b of boxes.slice(i + 1)) expect(apart(a, b)).toBe(true);
					// The page is full: what the boxes and the gaps between them leave empty is nothing.
					expect(Math.max(...boxes.map((b) => b.x + b.w))).toBeCloseTo(room.w);
					expect(Math.max(...boxes.map((b) => b.y + b.h))).toBeCloseTo(room.h);
				}
				// Every panel is there, and those that are not in the strip once and in their order.
				const once = content.panels.filter((p) => placeOf(p, room.h > room.w) !== 'strip');
				const order = ids(pages).map((p) => p.filter((id) => once.some((x) => x.id === id)));
				expect(order.flat()).toEqual(once.map((p) => p.id));
				expect(new Set(ids(pages).flat()).size).toBe(content.panels.length);
			});
});

describe('Network today at 1080p', () => {
	const pages = pagesOf(today, ROOMS['1080p and 4K'] as Size);
	it('has the numbers above each page with several panels, and the map alone', () => {
		expect(ids(pages)).toEqual([
			['p1', 'p2', 'p3', 'p4', 'p5', 'p6'],
			['p1', 'p2', 'p3', 'p4', 'p7', 'p8'],
			['p9'],
			['p1', 'p2', 'p3', 'p4', 'p10', 'p11']
		]);
	});
	it('keeps each chart near its own shape', () => {
		const p5 = pages[0]?.boxes.find((b) => b.panel.id === 'p5');
		// 8 of 12 columns, 6 steps high: 2.3 to 1.
		expect((p5?.w ?? 0) / (p5?.h ?? 1)).toBeGreaterThan(1.6);
		expect((p5?.w ?? 0) / (p5?.h ?? 1)).toBeLessThan(2.6);
	});
	it('gives a number room for its words, also on an upright screen', () => {
		for (const { content } of boards)
			for (const room of [ROOMS['1080p and 4K'], ROOMS['upright']] as Size[])
				for (const b of pagesOf(content.panels, room).flatMap((p) => p.boxes))
					if (b.panel.visual === 'number') expect(b.w).toBeGreaterThanOrEqual(264);
	});
	it('shares every page on an upright screen', () => {
		const tall = pagesOf(today, ROOMS['upright'] as Size);
		expect(tall.length).toBeLessThan(pages.length + 1);
		expect(
			tall.find((p) => p.boxes.some((b) => b.panel.id === 'p9'))?.boxes.length
		).toBeGreaterThan(4);
	});
});

describe('where a panel goes', () => {
	it('follows its size, and its own choice first', () => {
		expect(placeOf(sankey(8), false)).toBe('shared');
		expect(placeOf(sankey(), false)).toBe('shared');
		expect(placeOf(sankey(11), false)).toBe('own-page');
		expect(placeOf(sankey(11), true)).toBe('shared');
		expect(placeOf({ ...sankey(11), wall: 'strip' }, false)).toBe('strip');
		expect(placeOf(panel('a', { visual: 'map' }), false)).toBe('own-page');
		expect(placeOf(panel('a', { visual: 'number' }), false)).toBe('strip');
		expect(placeOf(panel('a', { visual: 'number', wall: 'own-page' }), false)).toBe('own-page');
		expect(placeOf(panel('a', { wall: 'hide' }), true)).toBe('hide');
	});
	it('leaves out what is hidden, and has no page for nothing', () => {
		const room = ROOMS['1080p and 4K'] as Size;
		expect(ids(pagesOf([panel('a', { wall: 'hide' }), panel('b')], room))).toEqual([['b']]);
		expect(pagesOf([panel('a', { wall: 'hide' })], room)).toEqual([]);
		expect(pagesOf([], room)).toEqual([]);
	});
	it('makes a page of the numbers when every other panel has a page of its own', () => {
		const n = (id: string): Panel => panel(id, { visual: 'number', width: 3, height: 2 });
		const map = panel('m', { visual: 'map', width: 12, height: 7 });
		const room = ROOMS['1080p and 4K'] as Size;
		expect(ids(pagesOf([n('n1'), n('n2'), map, n('n3'), sankey(20)], room))).toEqual([
			['n1', 'n2', 'n3'],
			['m'],
			['s']
		]);
		expect(ids(pagesOf([panel('t', { wall: 'strip' }), map], room))).toEqual([['t'], ['m']]);
	});
	it('loses no panel, whatever a dashboard has', () => {
		const looks = ['number', 'map', 'sankey', 'area', 'bars', 'waffle', 'text'] as const;
		const walls = ['auto', 'auto', 'auto', 'own-page', 'strip', 'hide'] as const;
		let seed = 7;
		const any = (n: number): number => (seed = (seed * 1103515245 + 12345) % 2147483648) % n;
		for (let i = 0; i < 300; i++) {
			const some = Array.from({ length: 1 + any(9) }, (_, k) =>
				panel(`p${k}`, {
					visual: looks[any(looks.length)] ?? 'text',
					width: 2 + any(11),
					height: 2 + any(11),
					wall: walls[any(walls.length)] ?? 'auto'
				})
			);
			const wanted = some.filter((p) => p.wall !== 'hide').map((p) => p.id);
			for (const room of Object.values(ROOMS))
				expect(new Set(ids(pagesOf(some, room)).flat())).toEqual(new Set(wanted));
		}
	});
	it('makes a page of numbers alone, and none of too many of them in a strip', () => {
		const room = ROOMS['1080p and 4K'] as Size;
		const numbers = Array.from({ length: 4 }, (_, i) =>
			panel(`n${i}`, { visual: 'number', width: 3, height: 2 })
		);
		const [page, ...more] = pagesOf(numbers, room);
		expect(more).toEqual([]);
		expect(Math.max(...(page?.boxes ?? []).map((b) => b.y + b.h))).toBeCloseTo(room.h);
		const many = Array.from({ length: 40 }, (_, i) => panel(`n${i}`, { visual: 'number' }));
		expect(ids(pagesOf(many, room)).flat()).toEqual(many.map((p) => p.id));
	});
});

it('names more things in a larger diagram, and never fewer', () => {
	const box = (h: number, limit?: number): Box => ({
		panel: sankey(limit),
		x: 0,
		y: 0,
		w: 1100,
		h
	});
	expect(widened(box(560, 11)).query?.limit).toBe(13);
	expect(widened(box(3000)).query?.limit).toBe(20);
	expect(widened(box(300, 8)).query?.limit).toBe(8);
	const area = { ...box(900), panel: panel('a') };
	expect(widened(area)).toBe(area.panel);
});

it('draws squares and numbers larger in a large place, and nothing else', () => {
	const at = (p: Panel, w: number, h: number): number => magnified({ panel: p, x: 0, y: 0, w, h });
	const waffle = today.find((p) => p.visual === 'waffle') as Panel;
	const area = today.find((p) => p.visual === 'area') as Panel;
	expect(at(waffle, 649, 800)).toBeCloseTo(1.97, 1);
	expect(at(waffle, 619, 421)).toBeCloseTo(1.52, 1);
	expect(at(waffle, 340, 400)).toBeCloseTo(1.03, 1);
	expect(at(waffle, 3000, 3000)).toBe(3);
	expect(at(today[0] as Panel, 280, 146)).toBe(1);
	expect(at(area, 3000, 3000)).toBe(1);
});
