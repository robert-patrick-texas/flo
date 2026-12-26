/** The usual periods, and what a period is called. */
import type { TimeRange } from '../state/terms.ts';

export const PERIODS: readonly { name: string; time: TimeRange }[] = [
	{ name: 'Last 15 minutes', time: { last: '15m' } },
	{ name: 'Last hour', time: { last: '1h' } },
	{ name: 'Last 6 hours', time: { last: '6h' } },
	{ name: 'Last 24 hours', time: { last: '24h' } },
	{ name: 'Today', time: { preset: 'today' } },
	{ name: 'Yesterday', time: { preset: 'yesterday' } },
	{ name: 'Today and yesterday', time: { preset: 'today-and-yesterday' } },
	{ name: 'Last 7 days', time: { last: '7d' } },
	{ name: 'Last 30 days', time: { last: '30d' } },
	{ name: 'Last 90 days', time: { last: '90d' } }
];
const UNIT: Record<string, string> = { m: 'minutes', h: 'hours', d: 'days' };

export function periodName(t: TimeRange): string {
	const known = PERIODS.find(
		(p) => (t.last && p.time.last === t.last) || (t.preset && p.time.preset === t.preset)
	);
	if (known) return known.name;
	return t.last ? `Last ${t.last.slice(0, -1)} ${UNIT[t.last.slice(-1)] ?? ''}` : 'Exact period';
}
