import { expect, test } from 'vitest';
import {
	amount,
	axis,
	covered,
	figure,
	inAndOut,
	percent,
	plural,
	signed,
	step,
	sum,
	whole,
	words
} from './format.ts';

test('a rate has three figures and a unit', () => {
	expect(words(6.56e9)).toBe('6.56 Gbps');
	expect(words(957e6)).toBe('957 Mbps');
	expect(words(52.24e6)).toBe('52.2 Mbps');
	expect(words(999.6e6)).toBe('1.00 Gbps');
	expect(words(914e3)).toBe('914 kbps');
	expect(words(1.2e12)).toBe('1.20 Tbps');
	expect(words(12)).toBe('12 bps');
});

test('a zero was measured, and no data is not a number', () => {
	expect(words(0)).toBe('0 bps');
	expect(words(null)).toBe('no data');
	expect(words(undefined, 'bytes')).toBe('no data');
});

test('bytes, packets and hosts have their own units', () => {
	expect(words(5e9, 'bytes')).toBe('5.00 GB');
	expect(words(834, 'hosts')).toBe('834');
	expect(words(12_345, 'hosts')).toBe('12,345');
	expect(words(12_345, 'flows')).toBe('12.3 k');
	expect(amount(1500, 'packets_per_second')).toEqual({ n: '1.50', u: 'kpps' });
});

test('a sum with a part that is not known is not known', () => {
	expect(sum([1, 2])).toBe(3);
	expect(sum([1, null])).toBeNull();
	expect(sum([])).toBe(0);
});

test('only an answer in which nothing is missing is 100% covered', () => {
	const of = (share: number | null, status = 'incomplete') =>
		covered({ status, share, lost: 0, silent: [], notes: [] } as never);
	expect(of(1, 'complete')).toBe('100% covered');
	expect(of(0.9996)).toBe('99.9% covered');
	expect(of(0.999)).toBe('99.9% covered');
	// What the API sends for one record lost in many millions.
	expect(of(0.9999999999999999)).toBe('99.9% covered');
	// A gap at another site leaves the share at 1.
	expect(of(1)).toBe('Not complete');
	expect(of(null)).toBe('Coverage not known');
	expect(of(0, 'none')).toBe('No data');
	expect(covered(undefined)).toBe('Coverage not known');
});

test('small words', () => {
	expect(percent(0.304)).toBe('30%');
	expect(percent(0.029)).toBe('2.9%');
	expect(percent(0.0004)).toBe('under 0.1%');
	expect(percent(3.26)).toBe('326%');
	expect(percent(1)).toBe('100%');
	expect(signed(-36.5e6)).toBe('−36.5 Mbps');
	expect(plural(1, 'router')).toBe('1 router');
	expect(plural(3, 'router')).toBe('3 routers');
});

test('a part never reads as all, and a little never as nothing', () => {
	expect([0.994, 0.9951, 0.99949, 0.9996].map(percent)).toEqual(['99%', '99.5%', '99.9%', '99.9%']);
	expect(words(0.004)).toBe('<0.01 bps');
	expect(words(0.006)).toBe('0.01 bps');
});

test('an axis has round lines', () => {
	expect(step(19, 4)).toBe(5);
	expect(step(0, 4)).toBe(1);
	expect(axis(19e9, 'bits_per_second')).toEqual({ unit: 'Gbps', per: 1e9 });
	expect(axis(400, 'bits_per_second')).toEqual({ unit: 'bps', per: 1 });
});

test('in and out are only added when both are known, or when only one was asked for', () => {
	expect(whole({ in: 3, out: 4 })).toBe(7);
	expect(whole({ in: 3, out: null })).toBeNull();
	expect(whole({ in: 3, out: undefined })).toBe(3);
});

test('different hosts in and out stay two figures', () => {
	expect(whole({ in: 24, out: 20 }, 'hosts')).toBeNull();
	expect(whole({ in: 24, out: undefined }, 'hosts')).toBe(24);
	expect(figure({ in: 24, out: 20 }, 'hosts')).toBe('24 in, 20 out');
	expect(figure({ in: 3e6, out: null })).toBe('3.00 Mbps in only');
	expect(figure({ in: null, out: null })).toBe('no data');
	expect(inAndOut({ in: 3e6, out: null })).toBe('3.00 Mbps in, no data out');
	expect(inAndOut({ in: 3e6, out: undefined })).toBe('3.00 Mbps in');
});
