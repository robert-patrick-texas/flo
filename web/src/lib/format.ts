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

/** 0.304 is "30%", and 0.029 is "2.9%". */
export function percent(share: number): string {
	const p = share * 100;
	if (p > 0 && p < 0.1) return 'under 0.1%';
	return (p >= 9.95 || p === 0 ? Math.round(p).toLocaleString('en-US') : p.toFixed(1)) + '%';
}

/** Rounded down, so that "100%" is only written where nothing is missing. */
export function covered(share: Value): string {
	if (share == null) return 'Coverage not known';
	return `${(Math.floor(share * 1000 + 1e-9) / 10).toFixed(share >= 1 ? 0 : 1)}% covered`;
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

/** In and out together: null when one of them has no data. undefined is a direction that nobody asked for. */
export const whole = (row: { in: Value; out: Value }): number | null =>
	row.in === null || row.out === null ? null : both(row);

/** What is known of in and out. Only for the order and the length of a bar: a figure says which part it is. */
export const both = (row: { in: Value; out: Value }): number => (row.in ?? 0) + (row.out ?? 0);
