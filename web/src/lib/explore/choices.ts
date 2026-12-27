/** What every tab of Explore keeps in the address of the page: the measure. And the questions that several parts ask. */
import type { Schema } from '../api/client.ts';
import { chart, type Question } from '../ask/ask.ts';
import type { Measure } from '../format.ts';
import { focus } from '../state/focus.svelte.ts';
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

/** Another page of Explore, with the same selection and measure. */
export function explore(path = '', options: Record<string, string> = {}): string {
	const m = focus.option('m');
	return focus.href(`/explore${path}`, { ...(m ? { m } : {}), ...options });
}

/** The headline and the chart below it ask the same, so it is asked once. */
export const byApp = (): Question =>
	chart({ kind: 'series', group_by: ['app'], limit: 20, measure: measure() }, 'app');

const SIZES = new Set(['bytes', 'packets', 'seconds']);
/** A size or a duration belongs to a whole conversation: no chart can answer it (contract/query.md). */
export const hasSize = (terms: readonly Schema['Term'][]): boolean =>
	terms.some((t) => SIZES.has(t.field));
