import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { ApiProblem, type Schema } from '../api/client.ts';
import { session } from '../state/session.svelte.ts';
import {
	ageOf,
	briefAge,
	captionOf,
	gapWords,
	hasGap,
	missing,
	nothing,
	slight,
	sure,
	troubleOf,
	unsure
} from './states.ts';

const info = (status: string, more = {}) =>
	({
		from: '2026-12-26T10:00:00Z',
		to: '2026-12-26T12:00:00Z',
		coverage: { status, share: 0.9, lost: 0, silent: [], notes: [], ...more }
	}) as unknown as Schema['Info'];
const silent = [
	{
		router: { kind: 'router', id: '314', name: 's14-wan-r01' },
		site: { kind: 'site', id: '114', name: 'S14' },
		from: '2026-12-26T10:10:00Z',
		to: '2026-12-26T10:20:00Z'
	}
];

beforeEach(() => void vi.useFakeTimers({ now: Date.parse('2026-12-26T12:00:00Z') }));
afterEach(() => void vi.useRealTimers());

test('partial names the router and the time', () => {
	expect(missing(info('incomplete', { silent, lost: 0.02, notes: ['A note.'] }))).toEqual([
		's14-wan-r01 at S14 was silent from 10:10 to 10:20.',
		'Lost on the way: 2.0% of the records.',
		'A note.'
	]);
	const [one] = silent;
	const long = { ...one, from: '2026-12-24T09:00:00Z' };
	expect(missing(info('incomplete', { silent: [long, { ...long, to: undefined }] }))).toEqual([
		's14-wan-r01 at S14 was silent from Dec 24, 09:00 to Dec 26, 10:20.',
		's14-wan-r01 at S14 has been silent since Dec 24, 09:00.'
	]);
	// The same period a day later: a time alone would be one of today.
	vi.setSystemTime('2026-12-27T12:00:00Z');
	expect(missing(info('incomplete', { silent }))).toEqual([
		's14-wan-r01 at S14 was silent from Dec 26, 10:10 to 10:20.'
	]);
	expect(missing(info('incomplete', { lost: 0.304 }))).toEqual([
		'Lost on the way: 30% of the records.'
	]);
	// Nothing is missing, and still the sum is not what a reader would take it for.
	expect(missing(info('complete', { notes: ['The total is the sum of the rows.'] }))).toEqual([
		'The total is the sum of the rows.'
	]);
	// Routers can send, and none of them counts yet: their interfaces have no roles.
	expect(missing(info('none'))[0]).toBe('No router that counts traffic reported in this period.');
	expect(gapWords(info('incomplete', { silent }))).toBe('No data from s14-wan-r01');
});

test('what is missing is not nothing', () => {
	const site = [{ field: 'site', values: ['107'] }];
	expect(nothing(site, info('complete'))).toMatch(/^No traffic matches\. Remove Site /);
	expect(nothing(site, info('incomplete'))).toBe(
		'No traffic in the part of the period that is known.'
	);
	expect(nothing([], info('none'))).toBe('Nothing is known of this period.');
});

test('a change is not sure when enough is missing to matter', () => {
	expect(unsure(info('complete'), info('complete'))).toBeUndefined();
	expect(unsure(info('complete'), info('incomplete'))).toBe('the period before is 90.0% covered.');
	expect(unsure(info('incomplete', { share: 1 }), info('complete'))).toBe(
		'this period is not complete.'
	);
	expect(unsure(info('complete'), undefined)).toBe(
		'the coverage of the period before is not known.'
	);
	expect(unsure(info('none'), info('incomplete'))).toBe(
		'this period has no data, and the period before is 90.0% covered.'
	);
	const most = info('incomplete', { share: 0.999 });
	expect(unsure(most, info('complete'))).toBeUndefined();
	expect(unsure(most, most)).toBeUndefined();
	expect(unsure(most, info('incomplete', { share: 0.989 }))).toBe(
		'this period is 99.9% covered, and the period before is 98.9% covered.'
	);
	// It still says how much there is, and names a site with a gap where the change is about that site.
	expect(sure(most, most)).toBe(
		'This period is 99.9% covered, and the period before is 99.9% covered.'
	);
	expect(sure(info('complete'), most)).toBe('The period before is 99.9% covered.');
	expect(sure(info('complete'), info('complete'))).toBe('Both periods are complete.');
	const gap = hasGap(info('complete'), info('incomplete', { silent }));
	expect(gap({ id: '114', name: 'S14' })).toBe(true);
	expect(gap({ id: '114', name: 'Backup' })).toBe(false);
	expect(gap({ id: '115', name: 'S15' })).toBe(false);
});

test('only a gap that is known to be small needs no amber', () => {
	const whole = info('complete', { share: 1 });
	expect(slight(whole, info('incomplete', { share: 0.999 }))).toBe(true);
	expect(slight(whole, info('incomplete', { share: 0.98 }))).toBe(false);
	expect(slight(info('incomplete', { share: 0.999, lost: 0.02 }))).toBe(false);
	// Another site was silent, or nobody knows: it can be much.
	expect(slight(info('incomplete', { share: 1 }))).toBe(false);
	expect(slight(info('incomplete', { share: undefined }))).toBe(false);
	expect(slight(info('none', { share: 0.999 }))).toBe(false);
	expect(slight(whole, undefined)).toBe(false);
});

test('a refusal says who may, and a failure what to do', () => {
	const refused = new ApiProblem({
		code: 'refused',
		status: 403,
		title: 'No.',
		next: 'Ask.',
		role: 'operator'
	});
	expect(troubleOf(refused).title).toBe('Only operators and admins can see this.');
	const away = new ApiProblem({
		code: 'database_away',
		status: 503,
		title: 'Away.',
		next: 'Wait.'
	});
	expect(troubleOf(away)).toEqual({ refused: false, title: 'Away.', next: 'Wait.' });
	expect(troubleOf(new Error('x')).next).toBe('Try again.');
});

test('an empty page says what to take away', () => {
	expect(nothing([{ field: 'port', values: ['445'] }])).toBe(
		'No traffic matches. Remove Port 445, or choose a longer period.'
	);
	expect(nothing([])).toContain('Choose a longer one');
});

test('a picture says which traffic it shows, when, and how complete', () => {
	const question = {
		view: 'counted',
		kind: 'total',
		time: {},
		selection: [{ field: 'port', values: ['445'] }]
	};
	expect(captionOf(question as never, info('incomplete'))).toBe(
		'Port 445  ·  Dec 26, 2026, 10:00 to 12:00 UTC  ·  90.0% covered'
	);
	// A panel of another route has no question, and can still say which way and when.
	expect(captionOf({ direction: 'out', selection: [] }, info('incomplete'))).toMatch(
		/^Everything {2}· {2}Outbound {2}· {2}Dec 26, 2026/
	);
	// A path names its two ends beside the selection.
	expect(
		captionOf({ ...question, near: 'site/1', far: '198.18.4.10' } as never, info('incomplete'))
	).toMatch(/^Site outside; Address, other end 198\.18\.4\.10; Port 445 {2}· /);
	expect(captionOf(undefined, info('incomplete'))).toMatch(/^Dec 26, 2026.* 90.0% covered$/);
	expect(captionOf(undefined, undefined)).toMatch(/^Copied \w+, /);
	// What another site sent is missing: the share stays at 1.
	expect(captionOf(question as never, info('incomplete', { share: 1 }))).toMatch(/ Not complete$/);
});

test('a picture of the demo says so', () => {
	session.version = { demo: true } as Schema['Version'];
	expect(captionOf(undefined, info('complete'))).toMatch(/^Demo network {2}· {2}Dec 26, 2026/);
	session.version = null;
});

test('a flo without any flow has no fresh data', () => {
	const at = (newest: string) => ({ ...info('none'), newest, age_seconds: 0 });
	expect(ageOf(at('0001-01-01T00:00:00Z'))).toBe('No flow has come yet');
	expect(ageOf(at('2026-12-26T12:00:00Z'))).toBe('0 s old');
	expect(ageOf(at('2026-12-26T12:00:00Z'), 40)).toBe('40 s old');
	const age = (seconds: number) => briefAge(at('2026-12-26T12:00:00Z'), seconds);
	expect([60, 125, 3 * 3600].map(age)).toEqual(['1 min old', '2 min old', '3 h old']);
});
