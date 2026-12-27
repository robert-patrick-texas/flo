/** The numbers behind each look, for the table and the file of a panel. */
import type { Answer } from '../ask/ask.ts';
import { grid, seriesOf } from '../charts/series.ts';
import { ofGrid, ofRanking, ofSeries, type Numbers } from '../table/numbers.ts';
import { fieldName, type Look } from './looks.ts';
import { joined } from './panels.ts';

/** A ranking with a column for each of its fields. */
export function ofRows(a: Answer): Numbers {
	const n = ofRanking(joined(a), fieldName(a.columns[0] ?? ''));
	if (a.columns.length < 2) return n;
	const names = (i: number, first: string): string[] =>
		a.rows[i]?.key.map((k) => k.name) ?? [first, ...a.columns.slice(1).map(() => '')];
	return {
		columns: [...a.columns.map((c) => ({ name: fieldName(c) })), ...n.columns.slice(1)],
		rows: n.rows.map((r, i) => ({ cells: [...names(i, String(r.cells[0])), ...r.cells.slice(1)] }))
	};
}

export function numbersOf(l: Look, a: Answer): Numbers {
	if (l.kind === 'series') return ofSeries(seriesOf(a));
	if (l.kind === 'ranking') return ofRows(a);
	if (l.kind === 'cross' && a.columns.length === 2)
		return ofGrid(grid(a), fieldName(a.columns[0] ?? ''), a.measure);
	if (l.kind === 'cross') return ofRows(a);
	const { measure } = a;
	return {
		columns: [{ name: 'Traffic' }, { name: 'In', measure }, { name: 'Out', measure }],
		rows: [{ cells: ['The whole period', a.total.in ?? null, a.total.out ?? null] }]
	};
}
