import { expect, test } from 'vitest';
import { FIRST, formOf, fresh, inputOf, mistakes, number, termsOf, type Rule } from './rules.ts';

const stored = (input: ReturnType<typeof inputOf>): Rule => ({
	...input,
	id: 101,
	created_at: '2026-12-01T00:00:00Z',
	updated_at: '2026-12-01T00:00:00Z',
	revision: 1,
	in_words: '',
	restricted: false,
	open: 0,
	opened_week: 0
});

test('a rule goes through its form and comes back the same', () => {
	const f = {
		...fresh('traffic'),
		name: 'Backup',
		over: '1.5',
		under: '0.2',
		unit: 'bits_per_second 1e9',
		search: ' app:backup ',
		direction: 'in' as const
	};
	const input = inputOf(f);
	expect(input.content).toEqual({
		focus: { time: { last: '1h' }, direction: 'in', search: 'app:backup' },
		measure: 'bits_per_second',
		over: 1.5e9,
		under: 2e8,
		for_minutes: 5
	});
	expect(inputOf(formOf(stored(input)))).toEqual(input);
});

test('each kind sends only what it uses', () => {
	expect(inputOf({ ...fresh('contact'), percent: '9', search: 'site:S01' }).content).toEqual({});
	expect(inputOf({ ...fresh('reached'), percent: '9', search: 'site:S01' }).content).toEqual({});
	expect(Object.keys(inputOf(fresh('router')).content).sort()).toEqual([
		'for_minutes',
		'silent_minutes'
	]);
	expect(inputOf({ ...fresh('fan-out'), minimum: '2' }).content.minimum).toBe(2e6);
});

test('a limit shows in the unit that a person would write', () => {
	const show = (over: number, measure: 'bits_per_second' | 'flows' = 'bits_per_second') => {
		const f = formOf(stored({ ...inputOf(fresh('traffic')), content: { over, measure } }));
		return `${f.over} ${f.unit}`;
	};
	expect(show(5e8)).toBe('500 bits_per_second 1e6');
	expect(show(2.5e9)).toBe('2.5 bits_per_second 1e9');
	expect(show(200)).toBe('0.2 bits_per_second 1e3');
	expect(show(1200, 'flows')).toBe('1200 flows 1');
});

test('a measure that the form does not have is never taken for another one', () => {
	const f = formOf(
		stored({ ...inputOf(fresh('traffic')), content: { over: 5e8, measure: 'bytes' } })
	);
	expect(f.over).toBe('');
});

test('the page can name what a rule is about', () => {
	const r = stored({
		...inputOf(fresh('circuit')),
		content: {
			circuits: [801, 802],
			focus: { time: {}, selection: [{ field: 'site', values: ['101'] }] }
		}
	});
	expect(termsOf(r)).toEqual([
		{ field: 'site', values: ['101'] },
		{ field: 'circuit', values: ['801', '802'] }
	]);
});

test('loss is measured over 5 minutes or more', () => {
	const f = { ...fresh('router'), percent: '5', minutes: '2' };
	expect(mistakes(f)).toEqual({ minutes: 'is 5 or more' });
	expect(mistakes({ ...f, minutes: '5' })).toEqual({});
	expect(mistakes({ ...f, percent: '' })).toEqual({});
});

test('what is no number is said, and a comma between thousands is one', () => {
	expect(number('12,500')).toBe(12_500);
	expect(number('')).toBeUndefined();
	expect(number('1,5')).toBeNaN();
	expect(mistakes({ ...fresh('traffic'), over: 'many', minutes: '-1' })).toEqual({
		over: 'is not a number',
		minutes: 'is not a number'
	});
});

test('the first rules are complete', () => {
	expect(FIRST.map((f) => f.input.kind)).toEqual(['router', 'circuit', 'contact']);
	expect(FIRST[1]?.input.content).toEqual({ percent: 90, for_minutes: 5 });
});
