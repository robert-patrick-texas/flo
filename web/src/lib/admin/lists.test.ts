import { expect, test } from 'vitest';
import { choices, chosenWords } from './lists.ts';

test('what is stored stays a choice, also when only its ID is known', () => {
	const list = { items: [{ id: 1, name: 'One' }] };
	const values = (id: number | null | undefined): string[] =>
		choices(list, (t) => t.name, 'None', { id }).map((c) => c.value);
	expect(values(9)).toEqual(['', '9', '1']);
	expect(values(1)).toEqual(['', '1']);
	expect(values(null)).toEqual(['', '1']);
	expect(choices(undefined, () => '', undefined, { id: 9 })).toEqual([
		{ value: '9', name: 'The one that it has now' }
	]);
});

test('one change takes 1,000 rows', () => {
	expect(chosenWords(0, 'router')).toBe('Choose routers first.');
	expect(chosenWords(1000, 'router')).toBe('1,000 chosen');
	expect(chosenWords(1001, 'router')).toContain('takes 1,000 at most');
});
