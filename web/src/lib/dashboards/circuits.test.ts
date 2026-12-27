import { expect, test } from 'vitest';
import type { Schema } from '../api/client.ts';
import { fullOf, moreOf } from './circuits.ts';

const use = (p95: number | null, rate = 1e9): Schema['CircuitUse'] => {
	const way = { rate, p95, peak: p95, minutes_over_80: 0 };
	return { in: way, out: way } as unknown as Schema['CircuitUse'];
};

test('a circuit that nobody measured is not called less full', () => {
	expect(moreOf([use(5), use(4)])).toBe('2 circuits more, all less full');
	expect(moreOf([use(null), use(null), use(null)])).toBe('3 circuits more, not measured');
	expect(moreOf([use(5), use(null), use(3, 0)])).toBe('3 circuits more, 2 of them not measured');
});

test('minutes that nobody knows are not "never"', () => {
	const of = (up: number | null, down: number | null): string => {
		const way = (minutes: number | null) => ({ rate: 1e9, p95: 9.3e8, minutes_over_80: minutes });
		return fullOf({
			in: way(up),
			out: way(down),
			coverage: { status: 'complete' }
		} as unknown as Schema['CircuitUse']);
	};
	expect(of(null, null)).toBe('');
	expect(of(null, 0)).toBe('');
	expect(of(0, 0)).toBe('Never over 80%');
	expect(of(null, 42)).toBe('Over 80%: 42 minutes out');
});
