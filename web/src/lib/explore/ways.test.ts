import { describe, expect, it } from 'vitest';
import { siteWays, movedIn, overTime } from './siteWays.ts';
import { answer, type Cells } from './waysMade.ts';

const clock = (at: number): string => new Date(at).toISOString().slice(11, 16);
const said = (rows: Cells[], series?: Cells[]) =>
	siteWays(answer(rows), series && answer(series), clock).map((s) =>
		[s.name, s.out, s.in, s.says, s.look ? 'look' : ''].join(' | ')
	);

describe('which site goes by which gateway', () => {
	it('says where the answers come in by another one, from a tenth on', () => {
		expect(
			said([
				['114', '201', 100, 0],
				['114', '202', 0, 500]
			])
		).toEqual(['S14 | 100% DC1 | 100% DC2 | Out by DC1, in by DC2 | look']);
		expect(
			said([
				['114', '201', 100, 90],
				['114', '202', 0, 10]
			])
		).toEqual(['S14 | 100% DC1 | 90% DC1, 10% DC2 | 10% comes in by another gateway | look']);
		expect(
			said([
				['114', '201', 100, 91],
				['114', '202', 0, 9]
			])
		).toEqual(['S14 | 100% DC1 | 91% DC1, 9.0% DC2 |  | ']);
	});
	const short = (all: string[]) => all.map((x) => x.replace(/ \|[^|]*\|[^|]*\|/, ':'));
	/** What it says of a site whose traffic goes by both gateways all the time. */
	const shared = (one: [number, number], two: [number, number]) => {
		const rows: Cells[] = [
			['122', '201', ...one],
			['122', '202', ...two]
		];
		return short(said(rows, rows))[0];
	};
	it('takes one ping, or a few packets, for no way out', () => {
		for (const [few, parts] of [
			[84, '99.9% DC1, under 0.1% DC2'],
			[25_000_000, '99.5% DC1, 0.5% DC2']
		] as const)
			expect(
				said([
					['114', '201', 5e9, 0],
					['114', '202', few, 50e9]
				])
			).toEqual([`S14 | ${parts} | 100% DC2 | Out by DC1, in by DC2 | look`]);
		const rows: Cells[] = [
			['114', '201', [1e9, 1e9, 1e9, 1e9, 1e9, 1e9], [1e9, 1e9, 1e9, 0, 0, 0]],
			['114', '202', [0, 0, 0, 0, 84, 0], [0, 0, 0, 1e9, 1e9, 1e9]]
		];
		expect(said(rows, rows)[0]).toContain('Only in changed, at 14:15 | look');
	});
	it('has no mark for a site that only takes a stream, and sends next to nothing by any gateway', () => {
		for (const rows of [
			[['114', '201', 84, 5e9]],
			[['114', '201', 1e6, 50e9]],
			[
				['114', '201', 1e6, 30e9],
				['114', '202', 9e5, 20e9]
			]
		] as Cells[][]) {
			expect(said(rows)[0]).not.toMatch(/Out by|look/);
			expect(said(rows, rows)[0]).not.toMatch(/Out by|look/);
		}
	});
	it('writes 100% only of all, so a mark for the answers does not hide that something went out there too', () => {
		expect(
			said([
				['114', '201', 803_811, 420_000],
				['114', '202', 8_087, 580_000]
			])
		).toEqual(['S14 | 99% DC1, 1.0% DC2 | 58% DC2, 42% DC1 | Two gateways in this period | ']);
		expect(
			said([
				['114', '201', 9_900, 100],
				['114', '202', 60, 0],
				['114', '130', 40, 0]
			])[0]
		).toContain('| 99% DC1, 1.0% by 2 others |');
		// What no firewall saw is no gateway: two routers cut one transfer at other moments.
		expect(
			said([
				['114', '201', 1000, 1000],
				['114', '0', 5, 0]
			])
		).toEqual(['S14 | 100% DC1 | 100% DC1 |  | ']);
	});
	it('says that two share the load, and puts what to look at first', () => {
		const two: Cells[] = [
			['122', '201', 600, 580],
			['122', '202', 400, 420]
		];
		expect(
			short(
				said(
					[['101', '201', 9000, 9000], ...two, ['114', '201', 10, 0], ['114', '202', 0, 10]],
					two
				)
			)
		).toEqual(['S14: Out by DC1, in by DC2 | look', 'S22: Two gateways share it | ', 'S01:  | ']);
	});
	it('says where most of each direction goes by another gateway, without a warning, and before those that share', () => {
		const differ: Cells[] = [
			['105', '105', 9_890, 490],
			['105', '202', 110, 9_510]
		];
		const two: Cells[] = [
			['122', '201', 60_000, 58_000],
			['122', '202', 40_000, 42_000]
		];
		expect(said([...two, ...differ], two)).toEqual([
			'S05 | 99% its own line, 1.1% DC2 | 95% DC2, 4.9% its own line | Mostly out by its own line, in by DC2 | ',
			'S22 | 60% DC1, 40% DC2 | 58% DC1, 42% DC2 | Two gateways share it | '
		]);
		expect(shared([670, 330], [330, 670])).toBe('S22: Mostly out by DC1, in by DC2 | ');
		expect(shared([660, 340], [340, 660])).toBe('S22: Two gateways share it | ');
		// What was not seen can have gone by the gateway of the answers.
		expect(
			said([
				['114', '201', 60, 5],
				['114', '202', 2, 95],
				['114', '0', 38, 0]
			])[0]
		).not.toContain('Mostly');
	});
	it('warns of no site whose gateways both carry both directions, whatever their sizes', () => {
		const share = 'S22: Two gateways share it | ';
		expect(shared([500, 500], [500, 50_000])).toBe(share);
		expect(shared([600, 500], [400, 600])).toBe(share);
		expect(shared([5000, 5000], [40, 5000])).toBe(share);
		expect(shared([5000, 5000], [0, 5000])).toBe('S22: 50% comes in by another gateway | look');
	});
	it('warns of no other gateway while a part of the way out was not seen', () => {
		expect(
			said([
				['114', '201', 90, 0],
				['114', '202', 0, 500],
				['114', '0', 10, 0]
			])
		).toEqual(['S14 | 90% DC1, 10% not seen | 100% DC2 | Mostly out by DC1, in by DC2 | ']);
	});
	it('says no more than it knows of a site without its points', () => {
		const rows: Cells[] = [
			['122', '201', 500, 500],
			['122', '202', 500, 500]
		];
		expect(short(said(rows))).toEqual(['S22: Two gateways in this period | ']);
		expect(short(said(rows, [['101', '201', 5, 5]]))).toEqual([
			'S22: Two gateways in this period | '
		]);
	});
	it('names a line of its own, and what no firewall saw is no other gateway', () => {
		expect(
			said([
				['114', '114', 100, 80],
				['114', '0', 0, 20]
			])
		).toEqual(['S14 | 100% its own line | 80% its own line, 20% not seen |  | ']);
	});
	it('says nothing of a part that two routers can differ by', () => {
		expect(
			said([
				['114', '201', 1000, 1000],
				['114', '0', 5, 0]
			])
		).toEqual(['S14 | 100% DC1 | 100% DC1 |  | ']);
	});
});

describe('a site that took another gateway', () => {
	const moved: Cells[] = [
		['114', '201', [5, 5, 5, 5, 1, 0, 0, 0, 0], [5, 5, 5, 5, 1, 0, 0, 0, 0]],
		['114', '202', [0, 0, 0, 0, 4, 5, 5, 5, 5], [0, 0, 0, 0, 4, 5, 5, 5, 5]]
	];
	it('has the time, once for both directions', () => {
		expect(said(moved, moved)).toEqual([
			'S14 | DC1 until 14:25, then DC2 | the same | Changed at 14:25 | '
		]);
	});
	it('is to look at when only one direction moved', () => {
		const half: Cells[] = [
			['114', '201', moved[0]?.[2] ?? 0, Array<number>(9).fill(1)],
			['114', '202', moved[1]?.[2] ?? 0, 0]
		];
		expect(said(half, half)).toEqual([
			'S14 | DC1 until 14:25, then DC2 | 100% DC1 | Only out changed, at 14:25 | look'
		]);
	});
	it('is not to look at when answers go on by both gateways', () => {
		const both: Cells[] = [
			['114', '201', [9, 9, 9, 9, 1, 1, 1, 1], [5, 5, 5, 5, 5, 5, 5, 5]],
			['114', '202', [1, 1, 1, 1, 9, 9, 9, 9], [5, 5, 5, 5, 5, 5, 5, 5]]
		];
		expect(said(both, both)[0]).toMatch(/Changed at 14:20 \| $/);
	});
	it('is asked for all sites with two gateways', () => {
		const many = Array.from({ length: 60 }, (_, i): Cells[] => [
			[String(200 + i), '201', 5, 5],
			[String(200 + i), '202', 5, 5]
		]).flat();
		const q = overTime([], { last: '1h' }, answer(many));
		expect(q?.selection?.[0]?.values).toHaveLength(60);
	});
	it('is none for two that take turns, or for a short visit', () => {
		const turns = answer([
			['114', '201', [5, 5, 5, 0, 0, 0, 5, 5, 5], 0],
			['114', '202', [0, 0, 0, 5, 5, 5, 0, 0, 0], 0]
		]);
		expect(movedIn(turns, '114', 'out')).toBeNull();
		const visit = answer([
			['114', '201', [5, 5, 5, 0, 0, 5, 5, 5], 0],
			['114', '202', [0, 0, 0, 5, 5, 0, 0, 0], 0]
		]);
		expect(movedIn(visit, '114', 'out')).toBeNull();
	});
	it('is asked for only where a site has two gateways', () => {
		expect(overTime([], { last: '1h' }, answer([['101', '201', 5, 5]]))).toBeNull();
		const q = overTime([], { last: '1h' }, answer([['101', '201', 5, 5], ...moved]));
		expect(q?.selection).toEqual([{ field: 'near.site', values: ['114'] }]);
		expect(q?.kind).toBe('series');
	});
});
