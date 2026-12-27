/** The traffic of each hour beside what is usual at that hour of the week. */
import type { Schema } from '#lib/api/client.ts';
import type { Series, Values } from '#lib/charts/series.ts';
import { insideOf, PLAIN } from '#lib/charts/series.ts';
import { plural, words, type Measure } from '#lib/format.ts';
import type { Numbers } from '#lib/table/numbers.ts';

export type Usual = Schema['Usual'];

/** The times of the hours, for the frame of a time chart. */
export function hoursOf(u: Usual, measure: Measure): Series {
	const start = Date.parse(u.start);
	const total = {
		key: 'total',
		name: 'Traffic',
		short: 'Traffic',
		slot: PLAIN,
		in: u.value,
		out: u.value,
		mean: { in: null, out: null }
	};
	const time = (i: number): number => start + i * u.step * 1000;
	return {
		time,
		step: u.step * 1000,
		inside: insideOf(time, Date.parse(u.info.from), Date.parse(u.info.to)),
		n: u.value.length,
		measure,
		dirs: ['in'],
		bands: [total],
		total,
		covered: u.value.map((v) => (v === null ? null : 1)),
		peak: null
	};
}

/**
 * Hours in which the traffic was above the highest of the weeks before, or below the lowest. Only hours that can be compared: a poor
 * one, in which routers were silent, is left out.
 */
export function outside(u: Usual): {
	above: number;
	below: number;
	compared: number;
	poor: number;
} {
	const out = { above: 0, below: 0, compared: 0, poor: 0 };
	for (const [i, v] of u.value.entries()) {
		const [low, high] = [u.low[i] ?? null, u.high[i] ?? null];
		if (v === null || low === null || high === null) continue;
		if (!u.sound[i]) {
			out.poor++;
			continue;
		}
		out.compared++;
		if (v > high) out.above++;
		if (v < low) out.below++;
	}
	return out;
}

/** The answer in one line. */
export function verdict(u: Usual): string {
	const { above, below, compared, poor } = outside(u);
	if (compared === 0)
		return poor > 0 ? 'Not known: routers were silent' : 'Nothing to compare with yet';
	const parts = [
		above > 0 ? `above it for ${plural(above, 'hour')}` : '',
		below > 0 ? `below it for ${plural(below, 'hour')}` : ''
	].filter(Boolean);
	const of = `the range of the last ${u.weeks} weeks`;
	const rest = poor > 0 ? `. ${plural(poor, 'hour')} not compared: routers were silent` : '';
	return parts.length === 0
		? `Within ${of}${rest}`
		: `Against ${of}: ${parts.join(', and ')}, of ${compared}${rest}`;
}

/** One hour in words: "1.20 Gbps. Usual: 1.10 Gbps, from 900 Mbps to 1.40 Gbps". */
export function hourWords(u: Usual, i: number, measure: Measure): string {
	const [v, usual] = [u.value[i] ?? null, u.usual[i] ?? null];
	const now =
		words(v, measure) + (v === null || u.sound[i] ? '' : ' at least, because routers were silent');
	if (usual === null) return `${now}. What is usual is not known`;
	return `${now}. Usual: ${words(usual, measure)}, from ${words(u.low[i], measure)} to ${words(u.high[i], measure)}`;
}

export const ofUsual = (u: Usual, measure: Measure): Numbers => {
	const start = Date.parse(u.start);
	const at = (list: Values, i: number): number | null => list[i] ?? null;
	return {
		columns: [
			{ name: 'Hour', time: true },
			...['Now', 'Usual', 'Lowest', 'Highest'].map((name) => ({ name, measure }))
		],
		rows: u.value.map((v, i) => ({
			cells: [start + i * u.step * 1000, v, at(u.usual, i), at(u.low, i), at(u.high, i)]
		}))
	};
};
