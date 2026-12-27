import { expect, test } from 'vitest';
import type { Schema } from '../api/client.ts';
import { fullOf } from '../dashboards/circuits.ts';
import { barWords, ofPort } from './use.ts';

/** Four steps of five minutes from 14:00 on, for a period that begins at 14:03. */
const page = (more: object = {}) =>
	({
		in: { p95: 640 },
		out: { p95: null },
		start: '2026-12-26T14:00:00Z',
		step: 300,
		counter_in: [900, 100, 850, 10],
		counter_out: [1, 1, 1, 1],
		flow_in: [700, 90, null, 5],
		flow_out: [1, 1, 1, 1],
		from_counters: true,
		info: { from: '2026-12-26T14:03:00Z', to: '2026-12-26T14:20:00Z' },
		...more
	}) as unknown as Schema['InterfacePage'];
const rate = { in: 1000, out: 500 };

test('a port has the 95th percentile of its page, and the rest from the same source', () => {
	const counted = ofPort(page(), rate);
	// Two minutes of the first step are inside the period, and all five of the third one.
	expect(counted.in).toEqual({ rate: 1000, p95: 640, peak: 900, minutes_over_80: 7 });
	expect(counted.out).toMatchObject({ rate: 500, p95: null, minutes_over_80: 0 });
	expect(counted.coverage.status).toBe('complete');
	const flows = ofPort(page({ from_counters: false }), rate);
	expect(flows.in).toMatchObject({ p95: 640, peak: 700, minutes_over_80: 0 });
	expect(flows.coverage.status).toBe('incomplete');
});

test('what is not known is no 0, and no share', () => {
	expect(ofPort(page(), null).in).toMatchObject({ rate: 0, peak: 900, minutes_over_80: null });
	const none = ofPort(page({ counter_in: [null, null] }), rate);
	expect(none.in).toMatchObject({ peak: null, minutes_over_80: null });
	expect(fullOf(ofPort(page(), null))).toBe('');
	// The page writes 79.7% as 80%, with the mark of a line that is nearly full.
	expect(ofPort(page({ counter_in: [797, 1, 1, 1] }), rate).in.minutes_over_80).toBe(2);
});

test('a port and a circuit say in the same words how long they were nearly full', () => {
	expect(fullOf(ofPort(page(), rate))).toBe('Over 80%: 7 minutes in');
	const calm = { p95: 10, peak: 10 };
	const low = page({ out: calm, counter_in: [1, 1, 1, 1] });
	expect(fullOf(ofPort(low, rate))).toBe('Never over 80%');
	expect(fullOf(ofPort({ ...low, counter_in: [1, null, 1, 1] }, rate))).toBe(
		'Not seen over 80%. Data is missing'
	);
	expect(barWords(900, 3600)).toContain(
		'means over 15 minutes, and the mark is the highest mean of 1 hour'
	);
});
