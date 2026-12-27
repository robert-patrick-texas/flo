/**
 * The period that a person chose last. The browser keeps it, as it keeps the theme, and a page that is opened without a word
 * about what to show begins with it. Exact times are not kept: next week nobody means them any more.
 */
import { partOf, readTime, sameTime, USUAL, type TimeRange } from './terms.ts';

const PLACE = 'flo.period';

/** The usual one is not kept: then the browser remembers nothing. */
export function remember(time: TimeRange, store: Storage = localStorage): void {
	if (sameTime(time, USUAL)) store.removeItem(PLACE);
	else if (!partOf(time)) store.setItem(PLACE, time.preset ?? time.last ?? '');
}

/** The pages about flows. A dashboard and a wall have a period of their own. */
const PAGES = /^\/($|(explore|insight|sites|hosts|servers|apps|routers|interfaces|quality)(\/|$))/;

/**
 * The address with the period that the browser remembers. null: it stays as it is. An address that says anything keeps its
 * meaning, because flo leaves the usual period out of the addresses that it writes.
 */
export function begun(at: Pick<Location, 'pathname' | 'search'>, store = localStorage) {
	const kept = store.getItem(PLACE);
	if (!kept || at.search !== '' || !PAGES.test(at.pathname)) return null;
	const time = readTime(kept);
	return sameTime(time, USUAL) || partOf(time) ? null : `${at.pathname}?t=${kept}`;
}
