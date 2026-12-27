import { expect, test } from 'vitest';
import type { Answer } from '../ask/ask.ts';
import { shareOf, shownWith } from './day.ts';

const row = (id: string, bytes: number | null) => ({
	key: [{ id, name: `n${id}` }],
	in: bytes,
	out: bytes === null ? null : 0
});
const answer = (rows: object[], rest = 0, status = 'complete'): Answer =>
	({
		columns: ['organization'],
		measure: 'bytes',
		info: { coverage: { status } },
		total: row('', 100),
		rows,
		rest: { count: rest, row: row('', rest) }
	}) as unknown as Answer;

test('a share that is not known is never 0', () => {
	expect(shareOf(answer([row('0', 18), row('7', 82)]), '0')).toBe(0.18);
	expect(shareOf(undefined, '0')).toBeNull();
	expect(shareOf(answer([row('0', null)]), '0')).toBeNull();
	expect(shareOf(answer([row('0', 18)], 0, 'none'), '0')).toBeNull();
	// The row is missing: nothing had no organization, or the limit cut it off.
	expect(shareOf(answer([row('7', 100)]), '0')).toBe(0);
	expect(shareOf(answer([row('7', 82)], 18), '0')).toBeNull();
});

test('the row that the page is about stays, however small it is', () => {
	const many = answer([
		...Array.from({ length: 20 }, (_, i) => row(String(i + 1), 5)),
		row('0', 1)
	]);
	expect(shownWith(many, '0', 5).map((r) => r.id)).toEqual(['1', '2', '3', '4', '5', '0']);
});
