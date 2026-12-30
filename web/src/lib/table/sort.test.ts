import { readFileSync } from 'node:fs';
import { expect, test } from 'vitest';
import { sorted } from './sort.ts';

test('what is not known stands last both ways', () => {
	const v = (x: number | null) => x;
	expect(sorted([2, null, 10, 1], v, false)).toEqual([1, 2, 10, null]);
	expect(sorted([2, null, 10, 1], v, true)).toEqual([10, 2, 1, null]);
});

test('names with numbers sort as people read them', () => {
	expect(sorted(['S10', 's2', 'S1'], (x) => x, false)).toEqual(['S1', 's2', 'S10']);
});

test('text has the order that the server gives it', () => {
	const file = new URL('../../../../testdata/sort-words.json', import.meta.url);
	const { words, sorted: right } = JSON.parse(readFileSync(file, 'utf8')) as {
		words: string[];
		sorted: string[];
	};
	expect(sorted(words, (w) => w, false)).toEqual(right);
});
