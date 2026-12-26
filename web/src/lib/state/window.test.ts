import { expect, test } from 'vitest';
import { canLater, LEAST, shift, zoomIn, zoomOut } from './window.ts';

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

test('a window moves by its own length, and never past the newest data', () => {
	expect(shift(part(3, 6), -1, w)).toEqual({ part: part(0, 3) });
	expect(shift(part(3, 6), 1, w)).toEqual({ part: part(6, 9) });
	expect(shift(part(8, 11), 1, w)).toEqual({ part: part(9, 12) });
	expect(shift(part(0, 12), -1, w)).toEqual({ whole: range(-12, 0), part: null });
	expect(canLater(part(8, 11), w)).toBe(true);
	expect(canLater(part(0, 12), w)).toBe(false);
});
