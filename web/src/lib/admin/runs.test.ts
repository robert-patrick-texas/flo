import { expect, test } from 'vitest';
import type { Schema } from '../api/client.ts';
import { gaps, shareOf, stretchesOf, worstFirst } from './runs.ts';

const row = (name: string, more: Partial<Schema['CoverageRow']>): Schema['CoverageRow'] => ({
	site: { kind: 'site', id: name, name },
	in: [1, 1, 1],
	out: [1, 1, 1],
	...more
});

test('silence, a part and "not known" stay three things', () => {
	expect(stretchesOf([1, 1, 0.5, 0, 0, null, 1])).toEqual([
		{ from: 0, to: 2, state: 'complete', value: 1 },
		{ from: 2, to: 3, state: 'part', value: 0.5 },
		{ from: 3, to: 5, state: 'silent', value: 0 },
		{ from: 5, to: 6, state: 'unknown', value: null },
		{ from: 6, to: 7, state: 'complete', value: 1 }
	]);
	expect(stretchesOf([])).toEqual([]);
	// The API rounds down, so 99.9% is a gap.
	expect(stretchesOf([0.999])[0]?.state).toBe('part');
});

test('a row with a part that is not known has no share', () => {
	expect(shareOf([1, 0.5])).toBe(0.75);
	expect(shareOf([1, null])).toBeNull();
	expect(shareOf([])).toBeNull();
});

test('what broke stands before what never worked, and that before what is complete', () => {
	const rows = [
		row('S10', {}),
		row('S2', {}),
		row('S3', { out: [null, null, null], no_router: true }),
		row('S4', { out: [1, 0, 1] }),
		row('S5', { in: [0.2, 0, 1] })
	];
	expect(worstFirst(rows).map((r) => r.site.name)).toEqual(['S5', 'S4', 'S3', 'S2', 'S10']);
	expect(rows.map(gaps)).toEqual([0, 0, 3, 1, 2]);
});
