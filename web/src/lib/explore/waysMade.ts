/** Made-up answers by site and gateway, for the tests of the ways. */
import type { Answer } from '../ask/ask.ts';

const FROM = Date.parse('2026-12-26T14:00:00Z');
const NAMES: Record<string, string> = { '0': 'Not seen', '201': 'DC1', '202': 'DC2', '114': 'S14' };
export type Cells = [
	site: string,
	gateway: string,
	out: number | number[],
	inside: number | number[]
];
const total = (v: number | number[]): number => [v].flat().reduce((a, b) => a + b, 0);
/** An answer by site and gateway. With lists it is one over time, a point each 5 minutes. */
export const answer = (rows: Cells[], by = ['near.site', 'gateway']): Answer => ({
	measure: 'bytes',
	columns: by,
	both_ends: false,
	points: Math.max(...rows.map((r) => [r[2]].flat().length)),
	start: new Date(FROM).toISOString(),
	info: {
		from: new Date(FROM).toISOString(),
		to: new Date(FROM + 3_600_000).toISOString(),
		step: 300
	} as Answer['info'],
	total: {
		key: [],
		out: rows.reduce((n, r) => n + total(r[2]), 0),
		in: rows.reduce((n, r) => n + total(r[3]), 0)
	},
	rest: { count: 0, row: { key: [], in: 0, out: 0 } },
	rows: rows.map(([site, gateway, out, back]) => ({
		key: [
			{ id: site, name: NAMES[site] ?? `S${site.slice(1)}` },
			{ id: gateway, name: NAMES[gateway] ?? '' }
		].slice(2 - by.length),
		out: total(out),
		in: total(back),
		points_out: [out].flat(),
		points_in: [back].flat()
	}))
});
