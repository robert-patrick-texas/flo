/** The numbers behind a chart, as rows. One form for the table on the page, the CSV file and the screen reader. */
import type { Schema } from '../api/client.ts';
import { whole, words, type Measure } from '../format.ts';
import { linkOf } from '../links.ts';
import { ranked, type Grid, type Ranked, type Series } from '../charts/series.ts';
import { valuesOf } from '../charts/stack.ts';
import type { Cell } from '../csv.ts';
import { when } from '../time.ts';

export interface Column {
	name: string;
	/** Numbers stand at the right. */
	measure?: Measure;
}
export interface NumberRow {
	cells: Cell[];
	/** The page of what the first cell names. */
	href?: string | undefined;
}
export interface Numbers {
	columns: Column[];
	rows: NumberRow[];
}
type Answer = Schema['Answer'];

export const shown = (value: Cell, column: Column | undefined): string =>
	value == null
		? 'no data'
		: typeof value === 'number'
			? words(value, column?.measure ?? 'hosts')
			: value;

/** The head of a column in a file says the unit, because the cells hold plain numbers. */
const UNIT: Partial<Record<Measure, string>> = {
	bits_per_second: 'bits per second',
	bytes: 'bytes',
	packets_per_second: 'packets per second'
};
export function toCells(n: Numbers): Cell[][] {
	const head = n.columns.map((c) => {
		const unit = c.measure && UNIT[c.measure];
		return unit ? `${c.name}, ${unit}` : c.name;
	});
	return [head, ...n.rows.map((r) => r.cells)];
}

/** A ranking: name, detail, in, out and both, and the period before where it was asked for. */
export function ofRanking(answer: Answer, name: string): Numbers {
	const { measure, rest } = answer;
	const rows: Ranked[] = ranked(answer);
	const field = answer.columns[0] ?? '';
	if (rest.count > 0)
		rows.push({ id: '', name: `${rest.count} more`, in: rest.row.in, out: rest.row.out });
	const columns: { name: string; value: (r: Ranked) => Cell; number: boolean; have: boolean }[] = [
		{ name, value: (r) => r.name, number: false, have: true },
		{
			name: 'Detail',
			value: (r) => r.detail ?? '',
			number: false,
			have: rows.some((r) => r.detail)
		},
		{ name: 'In', value: (r) => r.in, number: true, have: rows.some((r) => r.in !== undefined) },
		{ name: 'Out', value: (r) => r.out, number: true, have: rows.some((r) => r.out !== undefined) },
		{
			name: 'Both',
			value: whole,
			number: true,
			have: rows.some((r) => r.in !== undefined && r.out !== undefined)
		},
		{
			name: 'In, before',
			value: (r) => r.before?.in,
			number: true,
			have: rows.some((r) => r.before?.in !== undefined)
		},
		{
			name: 'Out, before',
			value: (r) => r.before?.out,
			number: true,
			have: rows.some((r) => r.before?.out !== undefined)
		}
	];
	const shown = columns.filter((c) => c.have);
	return {
		columns: shown.map((c) => ({ name: c.name, ...(c.number ? { measure } : {}) })),
		rows: rows.map((r) => ({
			href: linkOf(field, r.id),
			cells: shown.map((c) => c.value(r) ?? null)
		}))
	};
}

/** Each point of a time chart: its time, and in and out of each band. */
export function ofSeries(s: Series): Numbers {
	const bands = s.bands.length > 1 ? [...s.bands, s.total] : s.bands;
	return {
		columns: [
			{ name: 'Time' },
			...bands.flatMap((b) => [
				{ name: `${b.name}, in`, measure: s.measure },
				{ name: `${b.name}, out`, measure: s.measure }
			])
		],
		rows: Array.from({ length: s.n }, (_, i) => ({
			cells: [
				when(s.start + i * s.step),
				...bands.flatMap((b) => [valuesOf(b, 'in')[i] ?? null, valuesOf(b, 'out')[i] ?? null])
			]
		}))
	};
}

/** A cross: a row for each row, and a column for each column. */
export function ofGrid(g: Grid, name: string, measure: Measure = 'bits_per_second'): Numbers {
	return {
		columns: [{ name }, ...g.cols.map((c) => ({ name: c.name, measure }))],
		rows: g.rows.map((r, i) => ({ cells: [r.name, ...(g.value[i] ?? [])] }))
	};
}
