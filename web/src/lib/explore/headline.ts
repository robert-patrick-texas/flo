/** The answer that Explore begins with: how much of the traffic is what. */
import { ranked } from '../charts/series.ts';
import type { Answer } from '../ask/ask.ts';
import { whole, type Value } from '../format.ts';

export interface Lead {
	name: string;
	slot: number;
	/** 0 to 1, of the total. */
	share: number;
	/** It was chosen. Else it is the largest one. */
	chosen: boolean;
	in: Value;
	out: Value;
}
export type Headline =
	| { kind: 'lead'; lead: Lead }
	/** A measured zero. Whether nothing was missing, the coverage says. */
	| { kind: 'nothing' }
	/** There is traffic, and none of it is of what was chosen. */
	| { kind: 'none' }
	/** One direction has no data, so nobody knows the whole. */
	| { kind: 'unknown' };

/**
 * An application whose own amount is not known is left out: no share is made up for it. `own` is what the chosen ones have
 * together: the answer about all has no row for one without traffic. null: that is still on its way.
 */
export function headlineOf(
	answer: Answer,
	picked: readonly string[],
	own?: Answer['total']
): Headline | null {
	const total = whole(answer.total, answer.measure);
	if (total === null) return { kind: 'unknown' };
	if (total === 0) return { kind: 'nothing' };
	const rows = ranked(answer)
		.flatMap((r) => {
			const value = whole(r, answer.measure);
			return value === null ? [] : [{ ...r, value }];
		})
		.sort((a, b) => b.value - a.value);
	const chosen = picked.length === 1 ? rows.find((r) => r.id === picked[0]) : undefined;
	if (picked.length > 0 && !chosen) {
		if (!own) return null;
		const value = whole(own, answer.measure);
		if (value === null) return { kind: 'unknown' };
		if (value === 0) return { kind: 'none' };
		const lead = {
			name: '',
			slot: 9,
			share: value / total,
			chosen: true,
			in: own.in,
			out: own.out
		};
		return { kind: 'lead', lead };
	}
	const row = chosen ?? rows[0];
	if (!row) return { kind: 'unknown' };
	const lead = {
		name: row.name,
		slot: row.slot ?? 9,
		share: row.value / total,
		chosen: chosen !== undefined,
		in: row.in,
		out: row.out
	};
	return { kind: 'lead', lead };
}
