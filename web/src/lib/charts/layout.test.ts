import { expect, test } from 'vitest';
import { heatOf } from './heat.ts';
import { flowsOf, layout } from './sankey.ts';
import type { Grid } from './series.ts';

const key = (id: string, name: string, slot = 0) => ({ id, name, slot });
const west: Grid = {
	rows: [key('1', 'West'), key('2', 'East')],
	cols: [key('101', 'Microsoft 365', 1), key('106', 'Backup', 6)],
	value: [
		[10, 5],
		[20, null]
	]
};
const far: Grid = {
	rows: west.cols,
	cols: [key('201', 'DC1'), { id: '', name: 'Other', rest: true } as never, key('9', 'Unused')],
	value: [
		[25, 5, 0],
		[5, 0, 0]
	]
};

test('two tables join at their middle, and what has no traffic is left out', () => {
	const f = flowsOf([west, far], 1);
	expect(f.cols.map((c) => c.map((i) => i.id))).toEqual([
		['0:1', '0:2'],
		['1:101', '1:106'],
		['2:201', '2:rest']
	]);
	expect(f.links).toHaveLength(6);
	expect(f.links.every((l) => l.slot === 1 || l.slot === 6)).toBe(true);
	expect(f.cols[1]![0]!.slot).toBe(1);
	expect(f.cols[0]![0]!.slot).toBeUndefined();
});

test('every column fills the height, and the streams of a name fill its bar', () => {
	const f = flowsOf([west, far], 1);
	const g = layout(f, { x: [0, 100, 200], bar: 10, top: 20, height: 300, least: 15 });
	for (const col of [0, 1, 2]) {
		const own = g.nodes.filter((n) => n.col === col);
		expect(own[0]!.y).toBeCloseTo(20);
		expect(own.at(-1)!.y + own.at(-1)!.h).toBeCloseTo(320);
	}
	expect(g.nodes.find((n) => n.id === '1:101')!.value).toBe(30);
});

test('nothing at all does not break the picture', () => {
	expect(
		layout({ cols: [[], []], links: [] }, { x: [0, 1], bar: 1, top: 0, height: 10, least: 1 })
	).toEqual({
		nodes: [],
		links: []
	});
});

test('heat goes from 1 to 9, and the five highest have a place', () => {
	const h = heatOf(
		[
			[1, 10, null],
			[100, 1000, 0]
		],
		false
	);
	expect([1, 10, 100, 1000].map(h.step)).toEqual([1, 4, 6, 9]);
	// Each color is the same number of times the one before, and the key says how many.
	expect([h.low, h.high]).toEqual([1, 1000]);
	expect(h.times! ** 8).toBeCloseTo(1000);
	expect(heatOf([[1, 1000]], true).times).toBeNull();
	expect(h.rank(1, 1)).toBe(1);
	expect(h.rank(0, 2)).toBe(0);
	expect(heatOf([[5, 5]], true).step(5)).toBe(9);
	expect(heatOf([[0, null]], true).high).toBe(0);
});
