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

/**
 * What a wall and a read-only account read when they have no alert. Alerts about watched ranges are not for them, so they cannot
 * say that none is open.
 */
export const NONE_HERE = 'No open alert to show here';

/** What the bell, a wall and the page say while flo-worker is away. */
export const UNCHECKED = 'Alerts are not checked';

/** Whether nobody looks at the rules. The slowest ones have a turn every 5 minutes, so 10 are too long. */
export const unchecked = (status: Schema['Status'] | undefined): boolean =>
	!!status?.alert_rules_on && (status.alerts_checked_seconds ?? Infinity) >= 600;

/** What a wall and the page say when no rule is on. The bell is quiet then: that is a choice, and no fault of flo. */
export const RULELESS = 'No alert rule is on';

export const ruleless = (status: Schema['Status'] | undefined): boolean =>
	status?.alert_rules_on === 0;

/** The rules that are on, and how many of them flo cannot judge. undefined: not known yet. */
export type Looks = { on: number; blind: number } | undefined;

/** Whether somebody looks at everything. Only then is no alert good news. */
export const looks = (rules: Looks): boolean =>
	rules !== undefined && rules.on > 0 && rules.blind === 0;

/** What stands in place of the alerts when none is open. all: this account sees every alert. */
export function calm(rules: Looks, all: boolean): string {
	if (!rules) return 'flo does not know yet whether every rule was looked at.';
	const { on, blind } = rules;
	if (on === 0)
		return 'No rule is on, so flo would not tell you when something breaks. Add one under Rules.';
	if (blind === 0)
		return `${all ? 'Every rule was looked at, and none has a cause.' : 'Some alerts are for operators and admins only.'} New alerts show here by themselves.`;
	const why = 'Look under Rules for the reason.';
	return blind >= on
		? `flo cannot judge any rule now, so it does not know whether something is wrong. ${why}`
		: `flo cannot judge ${blind} of ${on} rules now.${all ? ' The others have no cause.' : ''} ${why}`;
}

/** The headline is an answer. */
export function headline(
	open: readonly Alert[],
	total: number,
	rules: Looks,
	all: boolean
): string {
	const critical = open.filter((a) => a.severity === 'critical').length;
	if (total === 0)
		return !all ? NONE_HERE : looks(rules) ? 'Nothing is wrong now' : 'No alert is open';
	const things = total === 1 ? 'One thing is wrong now' : `${total} things are wrong now`;
	return critical === 0
		? things
		: `${things}, ${critical === total ? (total === 1 ? 'and it is critical' : 'all critical') : `${critical} critical`}`;
}
