import { expect, test } from 'vitest';
import {
	isAbout,
	read,
	readTime,
	sameTime,
	USUAL,
	write,
	type Choice,
	type View
} from './terms.ts';

const none = (): null => null;
const usual: View = { choices: [], direction: 'both', whole: USUAL, part: null };
const keep = (): string => 'k1';

test('an empty address is the usual view, and the usual view has an empty address', () => {
	expect(read(new URLSearchParams(), none)).toEqual(usual);
	expect(write(usual, keep).toString()).toBe('');
});

test('a view goes into the address and back', () => {
	const view: View = {
		choices: [
			{ term: { field: 'site', op: 'is', values: ['101', '114'] } },
			{ term: { field: 'far.site', op: 'not', values: ['201'] } },
			{ term: { field: 'carrier', op: 'is', values: ['Example, Inc: 50%'] } }
		],
		direction: 'total',
		whole: { last: '7d' },
		part: { from: Date.parse('2026-12-26T14:00:00Z'), to: Date.parse('2026-12-26T15:10:00Z') }
	};
	const text = write(view, keep).toString();
	expect(read(new URLSearchParams(text), none)).toEqual(view);
});

test('an address of a host never goes into the address of the page', () => {
	const own: Choice[] = [
		{ term: { field: 'near.host', op: 'is', values: ['192.0.2.77'] }, label: 'Host 192.0.2.77' }
	];
	let kept: Choice[] = [];
	const text = write({ ...usual, choices: own }, (c) => ((kept = c), 'k1')).toString();
	expect(text).toBe('own=k1');
	expect(kept).toEqual(own);
	expect(read(new URLSearchParams(text), (k) => (k === 'k1' ? own : null)).choices).toEqual(own);
});

test('a key that this tab does not know is said, and stays in the address', () => {
	const view = read(new URLSearchParams('is=site:101&own=k9'), none);
	expect(view.lost).toBe('k9');
	expect(view.choices).toHaveLength(1);
	expect(write(view, keep).get('own')).toBe('k9');
});

test('what does not fit is left out', () => {
	const view = read(
		new URLSearchParams('is=site&is=:5&is=app:&is=app:%25zz&dir=up&t=soon&z=5/4'),
		none
	);
	expect(view).toEqual(usual);
	expect(readTime('0h')).toEqual(USUAL);
	expect(readTime('today')).toEqual({ preset: 'today' });
});

test('an address has 50 terms at most', () => {
	const many = new URLSearchParams(Array.from({ length: 80 }, (_, i) => ['is', `app:${i}`]));
	expect(read(many, none)).toMatchObject({ choices: { length: 50 }, cut: true });
	expect(read(new URLSearchParams('is=app:1'), none).cut).toBeUndefined();
});

test('a term is about the end that a chart shows', () => {
	const term = (field: string) => ({ field, values: ['1'] });
	expect(isAbout(term('site'), 'near.site')).toBe(true);
	expect(isAbout(term('near.site'), 'site')).toBe(true);
	expect(isAbout(term('site'), 'far.site')).toBe(false);
	expect(isAbout(term('group'), 'group')).toBe(true);
	expect(isAbout(term('group'), 'near.group')).toBe(false);
	expect(isAbout(term('app'), 'site')).toBe(false);
});

test('the same term twice is one term, and so is the same value', () => {
	const twice = read(new URLSearchParams('is=site:101&is=site:101,101&is=site:102'), none);
	expect(twice.choices.map((c) => c.term.values)).toEqual([['101'], ['102']]);
	const term = { field: 'site', values: ['101'] };
	const choices = [{ term }, { term: { ...term, op: 'is' as const } }];
	expect(write({ ...usual, choices }, keep).getAll('is')).toEqual(['site:101']);
});

test('the same period, however it is written', () => {
	expect(sameTime({ last: '1h' }, { last: '1h' })).toBe(true);
	expect(sameTime({ last: '1h' }, { last: '7d' })).toBe(false);
	const exact = { from: '2026-12-26T14:00:00Z', to: '2026-12-26T15:00:00Z' };
	expect(sameTime(exact, { ...exact, from: '2026-12-26T14:00:00.000Z' })).toBe(true);
	expect(sameTime(exact, { last: '1h' })).toBe(false);
});
