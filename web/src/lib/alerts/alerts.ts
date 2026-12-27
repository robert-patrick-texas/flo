/** What the page says of an alert, and where its chart is. */
import type { Schema } from '../api/client.ts';
import { inside } from '../inside.ts';
import { linkTo } from '../links.ts';
import { focus } from '../state/focus.svelte.ts';
import { clock, day, HOUR, length, MINUTE } from '../time.ts';

export type Alert = Schema['Alert'];

/** An open alert has no end yet, and its chart follows the clock. The address of a page holds that as a length. */
function periodOf({ time }: Alert['focus'], now: number): Schema['TimeRange'] {
	if (!time.from || time.to) return time;
	const minutes = Math.max(10, Math.ceil((now - Date.parse(time.from)) / MINUTE));
	if (minutes < 10_000) return { last: `${minutes}m` };
	return { last: `${Math.min(9999, Math.ceil(minutes / 60))}h` };
}

/** The chart of the cause, from an hour before it began. A page that flo does not have is that of Explore. */
export const chartOf = (a: Alert, now: number): string =>
	focus.hrefOf(inside(a.page, '/explore'), {
		...a.focus,
		time: periodOf(a.focus, now)
	});

/** The page of a thing that an alert is about, or nothing. A circuit has none: its interface has. */
export const pageOf = (ref: Schema['Ref']): string | undefined => linkTo(ref);

/** "12 minutes", or "less than a minute". A minute counts when it is over. */
export function lasted(a: Alert, now: number): string {
	const ms = (a.closed_at ? Date.parse(a.closed_at) : now) - Date.parse(a.opened_at);
	const minutes = Math.floor(ms / MINUTE);
	if (minutes < 2) return minutes < 1 ? 'less than a minute' : '1 minute';
	return length(minutes * 60);
}

/** "10:50", with the day when it is not today. */
export function at(time: string, now: number): string {
	const t = Date.parse(time);
	return day(t) === day(now) && Math.abs(now - t) < 24 * HOUR ? clock(t) : `${day(t)}, ${clock(t)}`;
}

/** The headline is an answer. */
export function headline(open: readonly Alert[], total: number): string {
	const critical = open.filter((a) => a.severity === 'critical').length;
	if (total === 0) return 'Nothing is wrong now';
	const things = total === 1 ? 'One thing is wrong now' : `${total} things are wrong now`;
	return critical === 0
		? things
		: `${things}, ${critical === total ? (total === 1 ? 'and it is critical' : 'all critical') : `${critical} critical`}`;
}
