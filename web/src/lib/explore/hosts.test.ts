import { expect, test } from 'vitest';
import type { Answer, Question } from '../ask/ask.ts';
import { byEnd, joined, wayOf } from './hosts.ts';

const question = (more: Partial<Omit<Question, 'time'>> = {}): Question => ({
	view: 'counted',
	kind: 'ranking',
	time: { last: '1h' },
	measure: 'hosts',
	group_by: ['near.host'],
	direction: 'out',
	...more
});
const is = (field: string, value: string) => ({ field, op: 'is' as const, values: [value] });

test('hosts by their contacts are asked for each kind of site, unless something chooses the near end', () => {
	const app = is('app', '106');
	expect(byEnd(question({ selection: [app] })).map((q) => q.selection)).toEqual([
		[app, { field: 'near.site_kind', op: 'is', values: ['field'] }],
		[app, { field: 'near.site_kind', op: 'is', values: ['data-center', 'gateway'] }],
		[app, { field: 'near.site', op: 'is', values: ['1', '2'] }]
	]);
	for (const more of [
		{ selection: [is('site', '101')] },
		{ selection: [is('far.scope', 'internet')] },
		{ measure: 'bytes' as const },
		{ group_by: ['app'] },
		{ view: 'interface' as const }
	])
		expect(byEnd(question(more)), JSON.stringify(more)).toEqual([question(more)]);
	const not = { field: 'site', op: 'not' as const, values: ['101'] };
	expect(byEnd(question({ selection: [not] }))).toHaveLength(3);
	// What came in is never whole without a chosen end, and a region can have sites of two kinds.
	expect(wayOf(question({ direction: 'in' }))).toBe('none');
	expect(wayOf(question({ group_by: ['near.region'] }))).toBe('none');
	expect(wayOf(question({ direction: 'in', selection: [is('site', '101')] }))).toBe('one');
});

test('the rows of all are one ranking, as complete as the least complete one', () => {
	const answer = (hosts: [string, number][], more: number, notes: string[]): Answer =>
		({
			measure: 'hosts',
			columns: ['near.host'],
			rows: hosts.map(([id, out]) => ({ key: [{ id, name: id }], out })),
			rest: { count: more, row: { key: [], out: 9 } },
			info: {
				coverage: { status: notes.length > 0 ? 'incomplete' : 'complete', silent: [], notes }
			}
		}) as unknown as Answer;
	const all = joined(
		[
			answer(
				[
					['192.0.2.1', 40],
					['192.0.2.2', 10]
				],
				7,
				[]
			),
			answer(
				[
					['198.51.100.1', 408],
					['192.0.2.1', 3]
				],
				0,
				['A note.']
			)
		],
		2
	);
	expect(all.rows.map((r) => [r.key[0]?.id, r.out])).toEqual([
		['198.51.100.1', 408],
		['192.0.2.1', 40]
	]);
	expect(all.rest).toMatchObject({ count: 8, row: { out: null } });
	expect(all.info.coverage).toMatchObject({ status: 'incomplete', notes: ['A note.'] });
});
