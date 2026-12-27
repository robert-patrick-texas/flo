/** The gaps of the coverage as numbers: one row for each, with its times. */
import type { Schema } from '#lib/api/client.ts';
import { stretchesOf } from '#lib/admin/runs.ts';
import { percent } from '#lib/format.ts';
import { linkTo } from '#lib/links.ts';
import type { Numbers } from '#lib/table/numbers.ts';

const WORD = { complete: 'Complete', part: 'A part', silent: 'Silent', unknown: 'Not known' };

type Grid = Schema['CoverageGrid'];
type Period = Pick<Schema['Info'], 'from' | 'to'>;

export const cellsOf = (g: Grid): number =>
	Math.max(1, ...g.sites.map((s) => Math.max(s.in.length, s.out.length)));

/**
 * When a cell begins; the number of the cells gives the end of the last one. The API cuts the time in round steps, so the
 * first cell can begin before the period, and the last one can end after it, in time that has not come yet. The grid does not
 * say its period: the headline does. It can be about another one for a moment, and then it cuts nothing.
 */
export function edgesOf(g: Grid, of: Period | undefined): (cell: number) => number {
	const n = cellsOf(g);
	const plain = (cell: number): number => Date.parse(g.start) + cell * g.step * 1000;
	const inside = (at: number, cell: number): boolean => plain(cell) < at && at < plain(cell + 1);
	const [from, to] = of ? [Date.parse(of.from), Date.parse(of.to)] : [NaN, NaN];
	return (cell) =>
		cell === 0 && inside(from, 0) ? from : cell === n && inside(to, n - 1) ? to : plain(cell);
}

export function gapsOf(g: Grid, of: Period | undefined): Numbers {
	const time = edgesOf(g, of);
	return {
		columns: [
			{ name: 'Site' },
			{ name: 'Direction' },
			{ name: 'From', time: true },
			{ name: 'To', time: true },
			{ name: 'State' },
			{ name: 'Covered' }
		],
		rows: g.sites.flatMap((site) =>
			(['in', 'out'] as const).flatMap((way) =>
				stretchesOf(site[way])
					.filter((s) => s.state !== 'complete')
					.map((s) => ({
						href: linkTo(site.site),
						cells: [
							site.site.name,
							way === 'in' ? 'In' : 'Out',
							time(s.from),
							time(s.to),
							WORD[s.state],
							s.value === null ? 'not known' : percent(s.value)
						]
					}))
			)
		)
	};
}
