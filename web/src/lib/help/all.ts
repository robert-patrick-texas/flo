/** The help of every page. Only what a person opens imports this file, so that no page waits for the texts. */
import { SECTIONS } from '../admin/sections.ts';
import { isAt, isGroup, PAGES } from '../frame/pages.ts';
import { lineFor, plain, sectionAt, type Help, type May, type Section } from './texts.ts';
import { TERMS } from './terms.ts';

export const ALL: readonly Help[] = Object.values(
	import.meta.glob<readonly Help[]>('./pages/*.ts', { eager: true, import: 'default' })
).flat();

export const helpAt = (route: string | null): Help | undefined =>
	ALL.find((h) => h.routes.includes(route ?? ''));
export const sectionOf = (help: Help | undefined, title: string): Section | undefined =>
	help?.sections[sectionAt(help.sections, title)];
export const sectionsFor = (help: Help, may: May): Section[] =>
	help.sections.filter((s) => may(s.role ?? 'read-only'));
/** The same in groups: what stands on the page as it opens, and what one step shows. */
export function byStep(help: Help, may: May): { first: string | undefined; sections: Section[] }[] {
	const out: ReturnType<typeof byStep> = [];
	for (const s of sectionsFor(help, may)) {
		const first = lineFor(s.first, may);
		const last = out.at(-1);
		if (last && last.first === first) last.sections.push(s);
		else out.push({ first, sections: [s] });
	}
	return out;
}
export const canFor = (help: Help, may: May): string[] =>
	help.can.flatMap((c) => lineFor(c, may) ?? []);

/** The path of a text below /help: "/dashboards/[id]" is "/dashboards/id". */
export const pathOf = (help: Help): string => help.routes[0].replace(/[[\]]/g, '');

const HREFS = [
	...PAGES.flatMap((p) => (isGroup(p) ? p.pages : [p])),
	...SECTIONS.flatMap((s) => s.pages)
].map((p) => p.href);
/** The place of a page in the menus: that of the longest address above it. */
const placeOf = (help: Help): number =>
	HREFS.reduce(
		(best, href, i) =>
			isAt(help.routes[0], href) && href.length > (HREFS[best]?.length ?? 0) ? i : best,
		-1
	);

/** All of them in the order of the menus. A page that a person cannot open is left out. */
export function byMenu(may: May): { name: string; pages: Help[] }[] {
	const sorted = [...ALL].sort((a, b) => placeOf(a) - placeOf(b));
	const inMenu = PAGES.map((p) => ({
		name: p.name,
		pages: sorted.filter((h) =>
			(isGroup(p) ? p.pages : may(p.role ?? 'read-only') ? [p] : []).some((q) =>
				isAt(h.routes[0], q.href)
			)
		)
	}));
	return [
		...inMenu,
		{ name: 'Not in the menu', pages: sorted.filter((h) => placeOf(h) < 0) }
	].filter((g) => g.pages.length > 0);
}

/** Whether a text has each word that was typed. */
const has = (typed: string, said: readonly (string | undefined)[]): boolean => {
	const text = said.join(' ').toLowerCase();
	return typed
		.toLowerCase()
		.split(/\s+/)
		.every((word) => text.includes(word));
};
const wordsOf = (s: Section, may: May): (string | undefined)[] => [
	plain(s.title),
	lineFor(s.first, may),
	s.line,
	s.shows,
	s.read,
	s.do
];
/** The sections of a page that have what was typed, or null when the page has it nowhere. */
export function found(help: Help, typed: string, may: May): Section[] | null {
	const sections = sectionsFor(help, may);
	if (typed.trim() === '') return [];
	const all = [
		help.title,
		help.what,
		...sections.flatMap((s) => wordsOf(s, may)),
		...canFor(help, may),
		...help.words.flatMap((w) => [w, TERMS[w]])
	];
	return has(typed.trim(), all) ? sections.filter((s) => has(typed.trim(), wordsOf(s, may))) : null;
}
