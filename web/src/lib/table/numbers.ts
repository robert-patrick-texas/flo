/** The numbers behind a chart, as rows. One form for the table on the page, the CSV file and the screen reader. */
import type { Schema } from '../api/client.ts';
import { percent, signed, whole, words, type Measure } from '../format.ts';
import { linkOf } from '../links.ts';
import { changeOf, type Change } from '../charts/change.ts';
import { UNSEEN } from '../charts/known.ts';
import { ranked, restOf, type Grid, type Ranked, type Series } from '../charts/series.ts';
import type { Cell } from '../csv.ts';
import { full } from '../time.ts';

export interface Column {
	name: string;
	/** Numbers stand at the right. */
	measure?: Measure;
	/** The cells are moments, in milliseconds. */
	time?: true;
	/** The cells say how much more or less: in the measure, or without one as a part of what was before. */
	change?: true;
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
			? column?.time
				? full(value)
				: column?.change
					? changed(value, column.measure)
					: words(value, column?.measure ?? 'hosts')
			: value;
const changed = (value: number, measure?: Measure): string =>
	measure
		? signed(value, measure)
		: value === Infinity
			? 'new'
			: (value < 0 ? '−' : '+') + percent(Math.abs(value));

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
	const cell = (v: Cell, i: number): Cell => {
		const c = n.columns[i];
		if (typeof v !== 'number') return v;
		if (c?.time) return new Date(v).toISOString().replace('.000', '');
		return c?.change && !c.measure ? (v === Infinity ? 'new' : Math.round(v * 1000) / 10) : v;
	};
	return [head, ...n.rows.map((r) => r.cells.map(cell))];
}

/** A ranking: name, detail, in, out and both. With the period before: how much each row changed, and what it was. */
export function ofRanking(answer: Answer, name: string): Numbers {
	const { measure } = answer;
	const rest = restOf(answer);
	const rows: Ranked[] = [...ranked(answer), ...(rest ? [rest] : [])];
	const field = answer.columns[0] ?? '';
	const change = (r: Ranked): Change => changeOf(r, measure);
	const compared = rows.some((r) => change(r).by !== null);
	const columns: {
		name: string;
		value: (r: Ranked) => Cell;
		number: boolean;
		have: boolean;
		as?: Omit<Column, 'name'>;
	}[] = [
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
			value: (r) => whole(r),
			number: true,
			have: measure !== 'hosts' && rows.some((r) => r.in !== undefined && r.out !== undefined)
		},
		{
			name: 'Change',
			value: (r) => change(r).by,
			number: true,
			have: compared,
			as: { measure, change: true }
		},
		{
			name: 'Percent',
			value: (r) => (change(r).by === 0 ? 0 : change(r).share),
			number: true,
			have: compared,
			as: { change: true }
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
		columns: shown.map((c) => ({ name: c.name, ...(c.as ?? (c.number ? { measure } : {})) })),
		rows: rows.map((r) => ({
			href: linkOf(field, r.id),
			cells: shown.map((c) => c.value(r) ?? null)
		}))
	};
}

/** Each point of a time chart: its time, and each band in the directions that were asked for. */
export function ofSeries(s: Series): Numbers {
	const bands = s.bands.length > 1 ? [...s.bands, s.total] : s.bands;
	return {
		columns: [
			{ name: 'Time', time: true },
			...bands.flatMap((b) => s.dirs.map((d) => ({ name: `${b.name}, ${d}`, measure: s.measure })))
		],
		rows: Array.from({ length: s.n }, (_, i) => ({
			cells: [s.time(i), ...bands.flatMap((b) => s.dirs.map((d) => b[d][i] ?? null))]
		}))
	};
}

/** A cross: a row for each row, and a column for each column. */
export function ofGrid(g: Grid, name: string, measure: Measure = 'bits_per_second'): Numbers {
	return {
		columns: [{ name }, ...g.cols.map((c) => ({ name: c.name, measure }))],
		rows: g.rows.map((r, i) => ({
			cells: [r.name, ...(g.value[i] ?? []).map((v) => (v === undefined ? UNSEEN : v))]
		}))
	};
}
