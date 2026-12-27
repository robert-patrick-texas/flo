import { expect, test } from 'vitest';
import { inOrder, kept, moved } from './order.ts';

test('one goes up or down, and the ends hold', () => {
	expect(moved([1, 2, 3], 2, -1)).toEqual([2, 1, 3]);
	expect(moved([1, 2, 3], 2, 1)).toEqual([1, 3, 2]);
	expect(moved([1, 2, 3], 1, -1)).toEqual([1, 2, 3]);
	expect(moved([1, 2, 3], 3, 1)).toEqual([1, 2, 3]);
	expect(moved([1, 2, 3], 9, 1)).toEqual([1, 2, 3]);
	const all = [{ id: 1 }, { id: 2 }, { id: 3 }];
	expect(inOrder(all, [3, 1]).map((x) => x.id)).toEqual([3, 1, 2]);
});

test('what is new joins a changed order at its end, and what is gone leaves it', () => {
	expect(kept([2, 1, 3], [1, 3, 4])).toEqual([1, 3, 4]);
	expect(kept([3, 1, 2], [1, 2, 3, 9])).toEqual([3, 1, 2, 9]);
});
