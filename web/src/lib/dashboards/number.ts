/** One large number: what it is, what stands below it, and whether it is sure. */
import { moves, type Answer, type Question } from '../ask/ask.ts';
import { seriesOf, type Values } from '../charts/series.ts';
import { figure, inAndOut, percent, sum, whole, words } from '../format.ts';
import { slight, unsure } from '../frame/states.ts';
import { clock, DAY, day, period } from '../time.ts';
import type { LookId } from './looks.ts';

export interface BigNumber {
	/** "17.3 Gbps", or "no data". */
	text: string;
	known: boolean;
	/** In and out, or the time that the number is about. */
	below: string[];
	/** The shape of the period. */
	line?: Values;
	/** "↑ 12% against the period before", why that is not sure, and whether little is missing. */
	change?: { text: string; unsure?: string; slight?: boolean };
}

/** With its question an answer can tell whether its period follows the clock. */
type Asked = Answer & { asked?: Question };
export function numberOf(id: LookId, a: Asked): BigNumber {
	return id === 'now' ? newest(a) : id === 'count' ? howMany(a) : overall(a);
}

/** The last point. When it has no data, nobody knows how much it is now: an older point is not now. */
function newest(a: Asked): BigNumber {
	const s = seriesOf(a);
	const at = s.n - 1;
	const last = { in: a.total.points_in?.[at], out: a.total.points_out?.[at] };
	const line = Array.from({ length: s.n }, (_, i) => sum(s.dirs.map((d) => s.total[d][i])));
	const known = at >= 0 && s.dirs.some((d) => last[d] != null);
	/** The data can end inside the last point. */
	const [from, to] = [s.time(at), Math.min(s.time(at + 1), Date.parse(a.info.to))];
	const today = day(from) === day(Date.now());
	const when =
		s.step >= DAY
			? `${day(from)} to ${day(to)}`
			: today
				? `${clock(from)} to ${clock(to)}`
				: period(from, to, { zone: false });
	const average = `on average ${figure(a.total, a.measure)}`;
	/** The title of the panel can say "now", and this period does not reach it. */
	const over = a.asked !== undefined && !moves([a.asked]);
	return {
		text: known ? figure(last, a.measure) : 'no data',
		known,
		below: !known
			? ['The newest point has no data']
			: over
				? [`Not now: ${when}`, average]
				: [inAndOut(last, a.measure), `${when}, ${average}`],
		line
	};
}

function overall(a: Answer): BigNumber {
	const now = whole(a.total, a.measure);
	const was = a.before
		? whole({ in: a.total.before_in, out: a.total.before_out }, a.measure)
		: null;
	const known = a.total.in != null || a.total.out != null;
	const out: BigNumber = {
		text: figure(a.total, a.measure),
		known,
		below: known ? [inAndOut(a.total, a.measure)] : []
	};
	if (!a.before) return out;
	const doubt = unsure(a.info, a.before);
	const text =
		now === null || was === null
			? 'The change is not known'
			: was === 0
				? now === 0
					? 'Nothing before either'
					: 'New: nothing before'
				: now === was
					? 'No change'
					: `${now < was ? '↓' : '↑'} ${percent(Math.abs(now - was) / was)} from ${words(was, a.measure)}`;
	return {
		...out,
		change: { text, ...(doubt ? { unsure: doubt, slight: slight(a.info, a.before) } : {}) }
	};
}

/** The terms that say which end is near (contract/query.md). Only then the hosts at the other end are not counted. */
const ENDS = /^((near|far)\..*|site|region|site_kind|host|address|label|organization|range)$/;
/** How many hosts have some traffic: the rows, and those that the limit cut off. */
function howMany(a: Asked): BigNumber {
	const { status } = a.info.coverage;
	const oneEnd = a.asked?.selection?.some((t) => t.op !== 'not' && ENDS.test(t.field));
	const n = a.rows.length + a.rest.count;
	if (status === 'none') return { text: 'no data', known: false, below: [] };
	return {
		text: n.toLocaleString('en-US'),
		known: true,
		// Hosts of a router that was silent are missing.
		below: [
			status === 'complete' ? 'in the whole period' : 'at least: a part of the data is missing',
			...(oneEnd
				? ['Not counted: those only at the other end']
				: a.asked?.search
					? ['Those only at the other end can be missing']
					: [])
		]
	};
}
