import { expect, test } from 'vitest';
import { periodName, recordsOf } from './periods.ts';

test('a period has a name, and a slow question says how much it reads', () => {
	expect(periodName({ last: '1h' })).toBe('Last hour');
	expect(periodName({ last: '14d' })).toBe('Last 14 days');
	expect(periodName({ from: 'a', to: 'b' })).toBe('Exact period');
	expect(recordsOf({ last: '14d' })).toBe('14 days of records');
	expect(recordsOf({ preset: 'today' })).toBe('the records of today');
	expect(recordsOf({ from: '2026-12-01T00:00:00Z', to: '2026-12-15T00:00:00Z' })).toBe(
		'14 days of records'
	);
	expect(recordsOf(undefined)).toBe('the records');
});
