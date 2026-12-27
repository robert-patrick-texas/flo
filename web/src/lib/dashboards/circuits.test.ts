import { expect, test } from 'vitest';
import type { Schema } from '../api/client.ts';
import { moreOf } from './circuits.ts';

const use = (p95: number | null, rate = 1e9): Schema['CircuitUse'] => {
	const way = { rate, p95, peak: p95, minutes_over_80: 0 };
	return { in: way, out: way } as unknown as Schema['CircuitUse'];
};

test('a circuit that nobody measured is not called less full', () => {
	expect(moreOf([use(5), use(4)])).toBe('2 circuits more, all less full');
	expect(moreOf([use(null), use(null), use(null)])).toBe('3 circuits more, not measured');
	expect(moreOf([use(5), use(null), use(3, 0)])).toBe('3 circuits more, 2 of them not measured');
});
