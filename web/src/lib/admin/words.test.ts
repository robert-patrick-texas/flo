import { beforeEach, expect, test } from 'vitest';
import { setZone } from '../time.ts';
import {
	at,
	listOf,
	lines,
	milliseconds,
	pairs,
	perSecond,
	rateOf,
	rateText,
	size,
	touches
} from './words.ts';

beforeEach(() => setZone('America/New_York'));

test('a rate is what people write, and never a guess', () => {
	expect(rateOf('100M')).toBe(100e6);
	expect(rateOf(' 1.5 Gbps ')).toBe(1.5e9);
	expect(rateOf('2500000')).toBe(2_500_000);
	for (const bad of ['', 'fast', '1,5G', '10 GB', '-1G', '1G 2G'])
		expect(rateOf(bad), bad).toBeNull();
	for (const rate of [64_000, 100e6, 1.544e6, 1e9, 10e9, 999])
		expect(rateOf(rateText(rate))).toBe(rate);
});

test('traffic that is not known is not called none', () => {
	expect(touches({ bytes_day: null, share_day: null })).toContain('not known');
	expect(touches({ bytes_day: 0, share_day: 0 })).toBe('It touches no traffic of the past day.');
	expect(touches({ bytes_day: 1.2e12, share_day: 0.034 })).toBe(
		'It touches 1.20 TB of the past day, 3.4% of all counted traffic.'
	);
	expect(touches({ bytes_day: 1.2e12, share_day: null })).toBe(
		'It touches 1.20 TB of the past day.'
	);
});

test('name=value lines come back as they were, and a bad line has its number', () => {
	expect(pairs('view=default\n\n site_field = Site=Code ')).toEqual({
		map: { view: 'default', site_field: 'Site=Code' },
		bad: null
	});
	expect(pairs('view=default\nno sign').bad).toBe(2);
	expect(pairs('=x').bad).toBe(1);
	expect(pairs(lines({ a: 'b', c: 'd=e' })).map).toEqual({ a: 'b', c: 'd=e' });
});

test('figures of a machine', () => {
	expect(size(134_217_728)).toBe('128 MiB');
	expect(size(0)).toBe('0 bytes');
	expect(milliseconds(210)).toBe('210 ms');
	expect(milliseconds(4100)).toBe('4.1 s');
	expect(perSecond(null)).toBe('no data');
	expect(perSecond(0.4)).toBe('0.4 a second');
	expect(at(null)).toBe('Never');
	expect(listOf('192.0.2.1, fe80::1\n\n2001:db8::1')).toEqual([
		'192.0.2.1',
		'fe80::1',
		'2001:db8::1'
	]);
});
