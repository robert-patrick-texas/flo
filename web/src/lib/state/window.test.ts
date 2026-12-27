import { expect, test } from 'vitest';
import { canIn, canLater, canOut, LEAST, MOST, roomy, shift, zoomIn, zoomOut } from './window.ts';

const H = 3_600_000;
const at = (h: number): number => Date.parse('2026-12-26T00:00:00Z') + h * H;
const part = (a: number, b: number) => ({ from: at(a), to: at(b) });
const w = { whole: part(0, 12), newest: at(12) };
const range = (a: number, b: number) => ({
	from: new Date(at(a)).toISOString(),
	to: new Date(at(b)).toISOString()
});

test('zooming in takes the middle half, and stops at ten minutes', () => {
	expect(zoomIn(part(0, 12), w)).toEqual({ part: part(3, 9) });
	const small = zoomIn({ from: at(1), to: at(1) + LEAST }, w).part!;
	expect(small.to - small.from).toBe(LEAST);
});

test('zooming out ends at the whole period, and only then widens it', () => {
	expect(zoomOut(part(3, 9), w)).toEqual({ part: null });
	expect(zoomOut(part(4, 6), w)).toEqual({ part: part(3, 7) });
	expect(zoomOut(part(0, 12), w)).toEqual({ whole: range(-12, 12), part: null });
});

test('zooming out ends at the longest period that flo takes, and earlier ends at 1970', () => {
	let now = part(0, 12);
	for (let i = 0; i < 30; i++) {
		const { whole } = zoomOut(now, { whole: now, newest: at(12) });
		now = whole ? { from: Date.parse(whole.from!), to: Date.parse(whole.to!) } : now;
	}
	expect(now).toEqual({ from: at(12) - MOST, to: at(12) });
	expect(canOut(now)).toBe(false);
	expect(canOut(part(0, 12))).toBe(true);
	const first = { from: MOST / 2, to: MOST * 1.5 };
	expect(shift(first, -1, { whole: first, newest: at(12) }).whole?.from).toBe(
		'1970-01-01T00:00:00.000Z'
	);
});

test('a window moves by its own length, and never past the newest data', () => {
	expect(shift(part(3, 6), -1, w)).toEqual({ part: part(0, 3) });
	expect(shift(part(3, 6), 1, w)).toEqual({ part: part(6, 9) });
	expect(shift(part(8, 11), 1, w)).toEqual({ part: part(9, 12) });
	expect(shift(part(0, 12), -1, w)).toEqual({ whole: range(-12, 0), part: null });
	expect(canLater(part(8, 11), w)).toBe(true);
	expect(canLater(part(0, 12), w)).toBe(false);
});

test('zooming in never makes a short window longer, or moves it past the newest data', () => {
	const short = { from: at(12) - LEAST / 2, to: at(12) };
	expect(zoomIn(short, w)).toEqual({ part: short });
	expect(canIn(short)).toBe(false);
	expect(canIn(part(0, 12))).toBe(true);
});

test('a part that was chosen has room for enough points, inside the chart', () => {
	const chart = part(0, 12);
	expect(roomy(part(3, 9), chart)).toEqual(part(3, 9));
	const end = { from: at(12) - 60_000, to: at(12) };
	expect(roomy(end, chart)).toEqual({ from: at(12) - LEAST, to: at(12) });
	const tiny = { from: at(0), to: at(0) + LEAST / 2 };
	expect(roomy({ from: at(0), to: at(0) + 60_000 }, tiny)).toEqual(tiny);
});
