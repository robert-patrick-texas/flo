import { beforeEach, expect, test } from 'vitest';
import {
	clock,
	day,
	fromInput,
	length,
	period,
	points,
	setZone,
	ticks,
	toInput,
	when
} from './time.ts';

const at = (text: string): number => Date.parse(text);
beforeEach(() => setZone('America/New_York'));

test('times are in the zone of flo', () => {
	expect(clock(at('2026-12-16T19:40:00Z'))).toBe('14:40');
	expect(clock(at('2026-12-16T05:00:00Z'))).toBe('00:00');
	expect(day(at('2026-12-16T03:00:00Z'))).toBe('Dec 15');
	expect(when(at('2026-12-16T15:10:00Z'))).toBe('Wed, Dec 16, 10:10');
	expect(period(at('2026-12-15T05:00:00Z'), at('2026-12-16T19:40:00Z'))).toBe(
		'Dec 15, 00:00 to Dec 16, 14:40 EST'
	);
	expect(period(at('2026-12-16T15:00:00Z'), at('2026-12-16T16:00:00Z'))).toBe(
		'Dec 16, 10:00 to 11:00 EST'
	);
});

test('ticks stand on round times, and a midnight has its date', () => {
	const t = ticks(at('2026-12-15T05:00:00Z'), at('2026-12-16T19:40:00Z'), 8);
	expect(t.map((x) => x.text)).toEqual([
		'Dec 15',
		'06:00',
		'12:00',
		'18:00',
		'Dec 16',
		'06:00',
		'12:00'
	]);
	expect(t.filter((x) => x.day)).toHaveLength(2);
});

test('ticks stay on the clock when it changes', () => {
	// On November 1, 2026 the clock goes back one hour at 02:00.
	const t = ticks(at('2026-11-01T04:00:00Z'), at('2026-11-02T05:00:00Z'), 6);
	expect(t.map((x) => x.text)).toEqual(['Nov 1', '06:00', '12:00', '18:00', 'Nov 2']);
});

test('ticks never pass their limit', () => {
	for (const hours of [0.1, 1, 7, 50, 2000, 20_000])
		expect(ticks(0, hours * 3_600_000, 6).length).toBeLessThanOrEqual(8);
});

test('an exact time goes through a form and back', () => {
	const t = at('2026-12-16T15:10:00Z');
	expect(toInput(t)).toBe('2026-12-16T10:10');
	expect(fromInput('2026-12-16T10:10')).toBe(t);
	expect(fromInput('')).toBeNull();
});

test('lengths', () => {
	expect(length(40)).toBe('40 s');
	expect(length(720)).toBe('12 minutes');
	expect(length(14 * 86_400)).toBe('14 days');
	expect(points(600)).toBe('10-minute points');
	expect(points(3600)).toBe('1-hour points');
});
