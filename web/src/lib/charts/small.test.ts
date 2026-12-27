import { expect, test } from 'vitest';
import { load } from './circuit.ts';
import { heatOf } from './heat.ts';
import { between } from './motion.svelte.ts';
import { squares } from './squares.ts';

test('squares always add up to 100', () => {
	expect(squares([47.4, 38.4, 12.2, 2])).toEqual([48, 38, 12, 2]);
	expect(squares([1, 1, 1])!.reduce((a, b) => a + b)).toBe(100);
	expect(squares([0, 0])).toBeNull();
	expect(squares([1, null])).toBeNull();
});

test('a circuit is judged by the number on the page', () => {
	expect(load(0.794)).toBe('fine');
	expect(load(0.796)).toBe('nearly');
	expect(load(0.946)).toBe('full');
});

test('a point without data is gone at once, and never moves through zero', () => {
	expect(between([10, 10, null], [20, null, 5])(0.5)).toEqual([15, null, 5]);
	expect(between([1], [1, 2])(0.5)).toEqual([1, 2]);
});

test('a heatmap without one known cell has no highest', () => {
	expect(heatOf([[null, null]], true)).toMatchObject({ high: null, low: null });
	expect(heatOf([[null, 0]], true).high).toBe(0);
	expect(heatOf([[null, 5]], true).high).toBe(5);
});
