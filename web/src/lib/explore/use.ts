/** How full a line was. A circuit has the figures of the page Capacity, and a port those of its own page: one line has the same ones everywhere. */
import type { Schema } from '../api/client.ts';
import { load } from '../charts/circuit.ts';
import { timesOf } from '../entity/five.ts';
import { length } from '../time.ts';

type Way = Pick<Schema['UseOneWay'], 'rate' | 'p95' | 'peak' | 'minutes_over_80'>;
/** What the bars and the words need. A circuit of POST /capacity/circuits is one. */
export interface LineUse {
	/** A rate of 0 is not known. */
	in: Way;
	out: Way;
	coverage: Pick<Schema['Coverage'], 'status'>;
}

/** The highest step and the time over 80% are from the same source as the 95th percentile. A gap is not an empty line. */
export function ofPort(
	p: Schema['InterfacePage'],
	rate: { in: number; out: number } | null
): LineUse {
	const { inside } = timesOf(p);
	const source = p.from_counters ? 'counter' : 'flow';
	const way = (dir: 'in' | 'out'): Way => {
		const known = p[`${source}_${dir}`].flatMap((v, i) =>
			v === null ? [] : [{ v, long: inside(i) }]
		);
		const own = rate?.[dir] ?? 0;
		const full = known.filter(({ v }) => own > 0 && load(v / own) !== 'fine');
		return {
			rate: own,
			p95: p[dir].p95,
			peak: known.length > 0 ? Math.max(...known.map((k) => k.v)) : null,
			minutes_over_80:
				own > 0 && known.length > 0 ? full.reduce((a, k) => a + k.long, 0) / 60_000 : null
		};
	};
	const gaps = [...p[`${source}_in`], ...p[`${source}_out`]].includes(null);
	return { in: way('in'), out: way('out'), coverage: { status: gaps ? 'incomplete' : 'complete' } };
}

/** What the bars are, by the seconds of a mean. Those of a circuit: contract/openapi/capacity.yaml. */
export const barWords = (bar = 900, mark = 300): string =>
	`The bar is the 95th percentile of means over ${length(bar)}, and the mark is the highest mean of ${length(mark)}.`;
