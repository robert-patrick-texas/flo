import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import {
	clock,
	DAY,
	day,
	fromInput,
	full,
	length,
	ofToday,
	period,
	points,
	setZone,
	ticks,
	toInput,
	when
} from './time.ts';

const at = (text: string): number => Date.parse(text);
beforeEach(() => {
	vi.useFakeTimers({ now: at('2026-12-26T15:00:00Z') });
	setZone('America/New_York');
});
afterEach(() => void vi.useRealTimers());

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

test('a time stands without its day only today, beside a day at most', () => {
	expect(ofToday(at('2026-12-26T07:20:00Z'), DAY)).toBe(true);
	expect(ofToday(at('2026-12-26T07:20:00Z'), DAY + 1)).toBe(false);
	// In the zone of flo that is yesterday, 23:30, and the same day a year ago.
	expect(ofToday(at('2026-12-26T04:30:00Z'))).toBe(false);
	expect(ofToday(at('2025-12-26T07:20:00Z'))).toBe(false);
});

test('a period in which the clock changes says the zone of both times', () => {
	expect(period(at('2026-11-01T05:30:00Z'), at('2026-11-01T06:30:00Z'))).toBe(
		'Nov 1, 01:30 EDT to 01:30 EST'
	);
	expect(period(at('2026-10-30T04:00:00Z'), at('2026-11-02T05:00:00Z'))).toBe(
		'Oct 30, 00:00 EDT to Nov 2, 00:00 EST'
	);
	const bare = { zone: false };
	expect(period(at('2026-11-01T05:30:00Z'), at('2026-11-01T06:30:00Z'), bare)).toBe(
		'Nov 1, 01:30 EDT to 01:30 EST'
	);
	expect(period(at('2026-12-16T15:00:00Z'), at('2026-12-16T16:00:00Z'), bare)).toBe(
		'Dec 16, 10:00 to 11:00'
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
	expect([60, 173, 3600, 49_800].map(length)).toEqual([
		'1 minute',
		'3 minutes',
		'1 hour',
		'14 hours'
	]);
	expect(length(14 * 86_400)).toBe('14 days');
	expect(points(600)).toBe('10-minute points');
	expect(points(3600)).toBe('1-hour points');
});

test('the hour that the clock skips has no tick of its own, and no tick stands twice', () => {
	const from = at('2027-03-14T05:00:00Z');
	const six = ticks(from, at('2027-03-14T11:00:00Z'), 12);
	expect(six.map((x) => x.text)).toEqual(
		'Mar 14,00:30,01:00,01:30,03:00,03:30,04:00,04:30,05:00,05:30,06:00,06:30,07:00'.split(',')
	);
	setZone('Europe/Berlin');
	for (const hours of [1, 3, 6, 12, 24]) {
		const start = at('2027-03-27T23:00:00Z');
		const times = ticks(start, start + hours * 3_600_000, 12).map((x) => x.at);
		expect(times).toEqual([...new Set(times)].sort((a, b) => a - b));
	}
});

test('a time that the clock skips is as long after the change', () => {
	expect(fromInput('2027-03-14T02:30')).toBe(at('2027-03-14T07:30:00Z'));
	setZone('Europe/Berlin');
	expect(fromInput('2027-03-28T02:30')).toBe(at('2027-03-28T01:30:00Z'));
	expect(fromInput('2027-03-28T03:30')).toBe(at('2027-03-28T01:30:00Z'));
});

test('a period of another year says its years', () => {
	setZone('UTC');
	expect(period(at('2025-12-26T10:00:00Z'), at('2026-12-26T10:00:00Z'))).toBe(
		'Dec 26, 2025, 10:00 to Dec 26, 2026, 10:00 UTC'
	);
	expect(period(at('2025-12-26T10:00:00Z'), at('2025-12-26T11:00:00Z'))).toBe(
		'Dec 26, 2025, 10:00 to 11:00 UTC'
	);
});

test('a full time tells the hour that comes twice apart', () => {
	const twice = [at('2026-11-01T05:30:00Z'), at('2026-11-01T06:30:00Z')];
	expect(twice.map(full)).toEqual(['Sun, Nov 1, 01:30 EDT', 'Sun, Nov 1, 01:30 EST']);
	expect(full(at('2025-12-26T15:00:00Z'))).toBe('Fri, Dec 26, 2025, 10:00 EST');
});

test('the ticks of more than a year say which one it is', () => {
	setZone('UTC');
	const to = at('2026-12-27T00:00:00Z');
	const names = (days: number, most = 8): string[] =>
		ticks(to - days * 86_400_000, to, most).map((t) => t.text);
	for (const days of [500, 800, 3000]) {
		const all = names(days);
		expect(new Set(all).size, all.join(' ')).toBe(all.length);
		expect(all[0]).toMatch(/, 20\d\d$/);
	}
	expect(names(500).filter((t) => t.includes(', '))).toHaveLength(2);
	expect(names(30).some((t) => t.includes(','))).toBe(false);
});
