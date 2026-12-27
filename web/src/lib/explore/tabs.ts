/** The views of Explore, and what each one is called in the tabs and in the title of the page. */
import { isPrivate, type Term } from '../state/terms.ts';
import { lineIn, scopeOf, subjectOf } from './subject.ts';

export const TABS: readonly (readonly [path: string, name: string])[] = [
	['', 'Overview'],
	['/conversations', 'Conversations'],
	['/compare', 'Compare'],
	['/time', 'Over time'],
	['/map', 'Map'],
	['/sankey', 'Sankey'],
	['/heatmap', 'Heatmap'],
	['/shares', 'Shares'],
	['/rankings', 'Rankings'],
	['/records', 'Flow records']
];

/** "/explore/map" is "/map", and Explore itself is "". */
export const viewOf = (path: string): string => path.replace(/^\/explore/, '').replace(/\/$/, '');

/**
 * The views of what is chosen stand beside the overview, only while there is such a thing or someone is there. A host on a line
 * has both of them.
 */
export function tabsFor(
	terms: readonly Term[],
	view: string
): readonly (readonly [string, string])[] {
	const { kind } = subjectOf(terms);
	const address = ['address', 'pair'].includes(kind) || view === '/address';
	const line = lineIn(terms) !== null || view === '/line';
	return [
		['', 'Overview'],
		...(address ? [['/address', kind === 'pair' ? 'These two' : 'This address'] as const] : []),
		...(line ? [['/line', 'This line'] as const] : []),
		...TABS.slice(1)
	];
}

/**
 * "Map · S14 Georgia · flo". The history of the browser keeps the title, so it never holds an address or a host (own.ts):
 * then it names the view alone.
 */
export function titleOf(terms: readonly Term[], path: string): string {
	const view = viewOf(path);
	const name = tabsFor(terms, view).find(([p]) => p === view)?.[1] ?? 'Explore';
	return [name, ...(terms.some(isPrivate) ? [] : [scopeOf(terms)]), 'flo'].join(' · ');
}
