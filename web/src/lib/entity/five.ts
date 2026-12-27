/** The five figures of an interface, side by side (R-19), in words and as numbers. */
import type { Schema } from '../api/client.ts';
import { insideOf, PLAIN, type Band, type Series } from '../charts/series.ts';
import { percent, words, type Value } from '../format.ts';
import type { Numbers } from '../table/numbers.ts';
import { points } from '../time.ts';

type Page = Schema['InterfacePage'];
export type Five = Schema['FiveFigures'];

/** The rate that the bars stand against: what was bought, or else what the port can do. */
export const rateOf = (f: Five): number | null => f.circuit_rate ?? f.port_speed;

/** Of the rate: 0 to 1, or more. null: one of the two is not known. */
export function share(value: Value, f: Five): number | null {
	const rate = rateOf(f);
	return value == null || !rate ? null : value / rate;
}

export const said = (value: Value): string => (value == null ? 'not known' : words(value));
export const explained = (f: Five): string =>
	f.explained === null ? 'not known' : percent(f.explained);

/** "15-minute means" */
export const means = (step: number): string => `${points(step).replace(' points', '')} means`;

export const ofFive = (p: Page): Numbers => ({
	columns: [
		{ name: 'Figure' },
		{ name: 'In', measure: 'bits_per_second' },
		{ name: 'Out', measure: 'bits_per_second' }
	],
	rows: [
		{ cells: ['Rate of the circuit', p.in.circuit_rate, p.out.circuit_rate] },
		{ cells: ['Speed of the port', p.in.port_speed, p.out.port_speed] },
		{ cells: ['Measured, mean', p.in.measured, p.out.measured] },
		{
			cells: [
				'Explained by flows',
				p.in.explained === null ? null : explained(p.in),
				p.out.explained === null ? null : explained(p.out)
			]
		},
		{ cells: ['95th percentile', p.in.p95, p.out.p95] }
	]
});

/** The steps as the frame of a time chart takes them. When the clocks change, a step is an hour longer or shorter: ask `time`. */
export function timesOf(p: Page): Series {
	const starts = p.starts?.map((t) => Date.parse(t));
	const [from, step, n] = [Date.parse(p.start), p.step * 1000, p.flow_in.length];
	const total: Band = {
		key: 'total',
		name: 'By flows',
		short: 'Flows',
		slot: PLAIN,
		in: p.flow_in,
		out: p.flow_out,
		mean: { in: null, out: null }
	};
	const time = (i: number): number => starts?.[i] ?? from + i * step;
	return {
		time,
		step,
		inside: insideOf(time, Date.parse(p.info.from), Date.parse(p.info.to)),
		n,
		measure: 'bits_per_second',
		dirs: ['in', 'out'],
		bands: [total],
		total,
		covered: [],
		peak: null
	};
}

/** The counters beside the flows, a row for each step. */
export function ofLines(p: Page): Numbers {
	const { time } = timesOf(p);
	const counted = p.counter_in.length > 0;
	const bits = 'bits_per_second' as const;
	const head = (['in', 'out'] as const).flatMap((d) => [
		...(counted ? [{ name: `Counted, ${d}`, measure: bits }] : []),
		{ name: `Flows, ${d}`, measure: bits }
	]);
	return {
		columns: [{ name: 'Time', time: true }, ...head],
		rows: p.flow_in.map((_, i) => ({
			cells: [
				time(i),
				...(counted ? [p.counter_in[i] ?? null] : []),
				p.flow_in[i] ?? null,
				...(counted ? [p.counter_out[i] ?? null] : []),
				p.flow_out[i] ?? null
			]
		}))
	};
}
