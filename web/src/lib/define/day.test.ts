import { expect, test } from 'vitest';
import type { Answer } from '../ask/ask.ts';
import { elsewhere, shareOf, shownWith } from './day.ts';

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

test('one that stands only at the other end of its conversations is named', () => {
	const of = (id: number, bytes_day: number | null, more: object = {}) => ({
		id,
		name: `n${id}`,
		enabled: true,
		bytes_day,
		...more
	});
	const here = answer([row('0', 18), row('7', 82)]);
	expect(elsewhere(here, [of(7, 82), of(8, 60)])).toEqual(['n8']);
	// Without traffic, not known, or turned off.
	expect(elsewhere(here, [of(8, 0), of(9, null), of(10, 5, { enabled: false })])).toEqual([]);
	// Its traffic can be all of those below it.
	expect(elsewhere(here, [of(6, 82), of(7, 82, { parent_id: 6 })])).toEqual([]);
	expect(elsewhere(answer([row('7', 82)], 18), [of(8, 60)])).toEqual([]);
	expect(elsewhere(answer([], 0, 'none'), [of(8, 60)])).toEqual([]);
});

test('the row that the page is about stays, however small it is', () => {
	const many = answer([
		...Array.from({ length: 20 }, (_, i) => row(String(i + 1), 5)),
		row('0', 1)
	]);
	expect(shownWith(many, '0', 5).map((r) => r.id)).toEqual(['1', '2', '3', '4', '5', '0']);
});
