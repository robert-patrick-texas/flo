/** Circuits against their rate, in words. What was not measured is never said to be low. */
import type { Schema } from '../api/client.ts';
import { percent, plural, words } from '../format.ts';
import { length } from '../time.ts';
import type { Numbers } from '../table/numbers.ts';

type Use = Schema['CircuitUse'];

/** Both ways have the same rate. Only then one picture can show both against it. */
export const oneRate = (u: Use): boolean => u.in.rate === u.out.rate;

/** "Main, Example-Carrier, 1.00 Gbps" */
export function detailOf(u: Use): string {
	const rate = !oneRate(u)
		? `${words(u.in.rate)} in, ${words(u.out.rate)} out`
		: u.in.rate > 0
			? words(u.in.rate)
			: 'rate not known';
	return [u.circuit.carrier, rate, u.from_counters ? '' : 'from flows: the line carries more']
		.filter(Boolean)
		.join(', ');
}

/** "Over 80%: 42 minutes in". The minutes of the two ways are never added up. */
export function fullOf(u: Use): string {
	const ways = [
		['in', u.in],
		['out', u.out]
	] as const;
	const over = ways.filter(([, w]) => (w.minutes_over_80 ?? 0) > 0);
	if (over.length > 0)
		return (
			'Over 80%: ' +
			over.map(([d, w]) => `${length((w.minutes_over_80 ?? 0) * 60)} ${d}`).join(', ')
		);
	if (ways.some(([, w]) => w.p95 === null || w.rate <= 0)) return '';
	return u.coverage.status === 'complete' ? 'Never over 80%' : 'Not seen over 80%. Data is missing';
}

/** The circuits that the panel has no room for. They are the less full ones, but for those that nobody has measured. */
export function moreOf(rest: readonly Use[]): string {
	const unknown = rest.filter((u) => [u.in, u.out].some((w) => w.p95 === null || w.rate <= 0));
	const more = `${plural(rest.length, 'circuit')} more`;
	if (unknown.length === 0) return `${more}, all less full`;
	return unknown.length === rest.length
		? `${more}, not measured`
		: `${more}, ${unknown.length} of them not measured`;
}

/** One way against its own rate, where the two differ. */
export const wayOf = (w: Schema['UseOneWay']): string =>
	w.rate > 0 && w.p95 !== null
		? `${percent(w.p95 / w.rate)} of ${words(w.rate)}${w.peak === null ? '' : `, peak ${percent(w.peak / w.rate)}`}`
		: 'no data';

export const ofCircuits = (items: readonly Use[]): Numbers => ({
	columns: [
		{ name: 'Circuit' },
		{ name: 'Site' },
		...(['in', 'out'] as const).flatMap((d) =>
			['rate', '95th percentile', 'peak'].map((n) => ({
				name: `${n}, ${d}`,
				measure: 'bits_per_second' as const
			}))
		)
	],
	rows: items.map((u) => ({
		cells: [
			u.circuit.name,
			u.site.name,
			...[u.in, u.out].flatMap((w) => [w.rate > 0 ? w.rate : null, w.p95, w.peak])
		]
	}))
});
