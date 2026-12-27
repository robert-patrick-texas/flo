/** What every tab of Explore keeps in the address of the page: the measure. And the questions that several parts ask. */
import { chart, type Answer, type Question } from '../ask/ask.ts';
import type { Measure } from '../format.ts';
import { focus } from '../state/focus.svelte.ts';
import { HOUR } from '../time.ts';
import { oneOf } from './fields.ts';

/** One choice for every chart (R-14). Different hosts are a ranking of their own: they cannot be added up. */
export const MEASURES: readonly { id: Measure; name: string }[] = [
	{ id: 'bits_per_second', name: 'Average rate' },
	{ id: 'bytes', name: 'Volume' },
	{ id: 'packets_per_second', name: 'Packets a second' },
	{ id: 'packets', name: 'Packets' },
	{ id: 'flows', name: 'Flow records' }
];
export const measure = (): Measure => oneOf(MEASURES, focus.option('m'), 'bits_per_second').id;

/** A scale of colors for each row (ColorChoice.svelte). */
export const byRow = (): boolean => focus.option('color') === 'row';

/** Another page of Explore, with the same selection and measure. */
export function explore(path = '', options: Record<string, string> = {}): string {
	const m = focus.option('m');
	return focus.href(`/explore${path}`, { ...(m ? { m } : {}), ...options });
}

/** The headline and the chart below it ask the same, so it is asked once. */
export const byApp = (): Question =>
	chart({ kind: 'series', group_by: ['app'], limit: 20, measure: measure() }, 'app');

/** Whether all that is known of a period lies in its last hours. */
export function isNew({ covered = [], start, info }: Answer): boolean {
	const first = covered.findIndex((share) => share !== null && share > 0);
	const begin = Date.parse(start ?? '') + first * (info.step ?? 0) * 1000;
	return first >= 0 && begin > Date.parse(info.to) - 6 * HOUR;
}
