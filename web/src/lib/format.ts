/** Numbers as people read them: three figures, then a unit. The only place that writes one. */
import type { Schema } from './api/client.ts';

export type Measure = Schema['Measure'];
export type Value = number | null | undefined;
export interface Amount {
	n: string;
	/** Empty for a plain count. */
	u: string;
}

const UNITS: Record<Measure, readonly string[]> = {
	bits_per_second: ['bps', 'kbps', 'Mbps', 'Gbps', 'Tbps', 'Pbps'],
	bytes: ['bytes', 'kB', 'MB', 'GB', 'TB', 'PB'],
	packets_per_second: ['pps', 'kpps', 'Mpps', 'Gpps'],
	packets: ['', 'k', 'M', 'G', 'T'],
	flows: ['', 'k', 'M', 'G', 'T'],
	hosts: ['']
};

/** "0" is a zero that was measured. A value that is not known is never written as a number. */
export function amount(value: number, measure: Measure = 'bits_per_second'): Amount {
	const units = UNITS[measure];
	const abs = Math.abs(value);
	if (units.length === 1 || (abs < 1000 && units[0] === ''))
		return { n: Math.round(abs).toLocaleString('en-US'), u: '' };
	let k = 0;
	let v = abs;
	while (v >= 999.5 && k < units.length - 1) {
		v /= 1000;
		k++;
	}
	return { n: three(v, k === 0), u: units[k] ?? '' };
}

function three(v: number, whole: boolean): string {
	if (v === 0) return '0';
	if (v < 0.005) return '<0.01';
	if (whole && Number.isInteger(v)) return String(v);
	return v >= 99.95 ? v.toFixed(0) : v >= 9.995 ? v.toFixed(1) : v.toFixed(2);
}

/** "6.56 Gbps", or "no data". */
export function words(value: Value, measure: Measure = 'bits_per_second'): string {
	if (value == null) return 'no data';
	const a = amount(value, measure);
	return a.u === '' ? a.n : `${a.n} ${a.u}`;
}

/** "+339 Mbps" and "−36.5 Mbps". */
export function signed(value: number, measure: Measure = 'bits_per_second'): string {
	return (value < 0 ? '−' : '+') + words(value, measure);
}

/** A part is never all: it is rounded down to 99.9. */
const partly = (share: number): string =>
	Math.min(99.9, Math.floor(share * 1000 + 1e-9) / 10).toFixed(1);

/** 0.304 is "30%", 0.029 is "2.9%", and 0.9996 is "99.9%". */
export function percent(share: number): string {
	const p = share * 100;
	if (p > 0 && p < 0.1) return 'under 0.1%';
	if (p >= 99.5 && p < 100) return partly(share) + '%';
	return (p >= 9.95 || p === 0 ? Math.round(p).toLocaleString('en-US') : p.toFixed(1)) + '%';
}

/**
 * How complete an answer is. "100%" is only written where nothing is missing: a share is rounded down, and what is missing at
 * another site leaves it at 1 (contract/query.md).
 */
export function covered(c: Schema['Coverage'] | undefined): string {
	if (c?.status === 'none') return 'No data';
	if (c?.share == null) return 'Coverage not known';
	if (c.share >= 1) return c.status === 'complete' ? '100% covered' : 'Not complete';
	return `${partly(c.share)}% covered`;
}

export const count = (n: number): string => Math.round(n).toLocaleString('en-US');

/** "1 router", "3 routers". */
export const plural = (n: number, one: string, many = one + 's'): string =>
	`${count(n)} ${n === 1 ? one : many}`;

/** A round step that gives about `lines` lines up to `max`. */
export function step(max: number, lines: number): number {
	if (!(max > 0)) return 1;
	const raw = max / lines;
	const p = 10 ** Math.floor(Math.log10(raw));
	const m = raw / p;
	return (m > 5 ? 10 : m > 2.5 ? 5 : m > 2 ? 2.5 : m > 1 ? 2 : 1) * p;
}

/** The unit of an axis, and how much of the measure it is. */
export function axis(max: number, measure: Measure): { unit: string; per: number } {
	const units = UNITS[measure];
	let k = 0;
	while (max / 1000 ** k >= 1000 && k < units.length - 1) k++;
	return { unit: units[k] ?? '', per: 1000 ** k };
}

/** A sum in which one value that is not known makes the sum not known. */
export const sum = (values: readonly Value[]): number | null =>
	values.reduce<number | null>((a, v) => (a === null || v == null ? null : a + v), 0);

/** A row then holds an average, and not a sum or a number of the whole period. */
export const isRate = (measure: Measure): boolean => measure.endsWith('_per_second');

interface Ways {
	in: Value;
	out: Value;
}
/** Different hosts are never added up: one host can stand on both sides. */
const cannotAdd = (row: Ways, measure?: Measure): boolean =>
	measure === 'hosts' && row.in != null && row.out != null;

/**
 * In and out together: null when one of them has no data, and for different hosts. undefined is a direction that nobody
 * asked for.
 */
export const whole = (row: Ways, measure?: Measure): number | null =>
	row.in === null || row.out === null || cannotAdd(row, measure) ? null : both(row);

/** The figure of a row: "6.56 Gbps", "3.10 Gbps in only", or "24 in, 20 out" for different hosts. */
export function figure(row: Ways, measure: Measure = 'bits_per_second'): string {
	if (cannotAdd(row, measure)) return inAndOut(row, measure);
	if (row.in == null && row.out == null) return words(null);
	const only = row.in === null ? ' out only' : row.out === null ? ' in only' : '';
	return words(both(row), measure) + only;
}

/** "3.10 Gbps in, 1.20 Gbps out". A direction that nobody asked for is not there. */
export const inAndOut = (row: Ways, measure?: Measure): string =>
	(['in', 'out'] as const)
		.filter((d) => row[d] !== undefined)
		.map((d) => `${words(row[d], measure)} ${d}`)
		.join(', ');

/** What is known of in and out. Only for the order and the length of a bar: a figure says which part it is. */
export const both = (row: Ways): number => (row.in ?? 0) + (row.out ?? 0);
