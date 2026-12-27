import type { Term } from '../state/terms.ts';
import { plain } from '../state/terms.ts';
import { some, type FieldOf } from './fields.ts';

/**
 * The near side of the Sankey: regions, then the sites of the chosen region, then the ranges of the chosen site. A host has no
 * level below it, and then there is no such column.
 */
export function levelOf(terms: readonly Term[], regions: number): FieldOf | null {
	const has = (...fields: string[]): boolean =>
		terms.some((t) => {
			const end = /^(far|dst)\./.test(t.field);
			return !end && (t.op ?? 'is') === 'is' && fields.includes(plain(t.field));
		});
	const level = has('host', 'address', 'range')
		? []
		: has('site')
			? some('near.range')
			: has('region') || regions < 2
				? some('near.site')
				: some('near.region');
	return level[0] ?? null;
}
