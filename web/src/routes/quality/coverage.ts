/** The gaps of the coverage as numbers: one row for each, with its times. */
import type { Schema } from '#lib/api/client.ts';
import { stretchesOf } from '#lib/admin/runs.ts';
import { percent } from '#lib/format.ts';
import { linkTo } from '#lib/links.ts';
import type { Numbers } from '#lib/table/numbers.ts';

const WORD = { complete: 'Complete', part: 'A part', silent: 'Silent', unknown: 'Not known' };

export function gapsOf(g: Schema['CoverageGrid']): Numbers {
	const start = Date.parse(g.start);
	const time = (cell: number): number => start + cell * g.step * 1000;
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
