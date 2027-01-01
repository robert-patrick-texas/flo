/**
 * What the help of a page holds. The texts themselves are in pages/, one file for each part of the menu. They load when somebody opens
 * help (all.ts): a page takes from here the types and the address of the guide, and nothing more.
 */
import type { Schema } from '../api/client.ts';
import type { Term } from './terms.ts';

type Role = Schema['AccountRole'];
/** Whether a person has this role, or a higher one. */
export type May = (role: Role) => boolean;

/** The three parts of the ? of a panel, 60 words at most. A panel has a ? only where a person could read it wrong. */
interface Asked {
	/** What stands there. */
	shows: string;
	/** What a mark or a color means. */
	read: string;
	/** The next step. */
	do: string;
}
export type Section = {
	/** As it stands on the page. What changes stands in <>: "<A circuit> over time". */
	title: string;
	/** One line. */
	line: string;
	/** The least role that sees it. */
	role?: Role;
	/** The step that shows it, where the page does not open with it. "to see:" comes after it: 'Click "Watched ranges"'. */
	first?: Can;
} & (Asked | { [part in keyof Asked]?: never });

/** What a person can do. Where that takes a role, only those who have it read the line. */
export type Can = string | { role: Role; line: string };
export const lineFor = (can: Can | undefined, may: May): string | undefined =>
	typeof can === 'object' ? (may(can.role) ? can.line : undefined) : can;

export interface Help {
	/** Each route that this text is about, such as "/sites/[id]". The first one gives the address of the text below /help. */
	routes: readonly [string, ...string[]];
	title: string;
	/** What the page answers. */
	what: string;
	/** In the order of the page. */
	sections: readonly Section[];
	/** 4 at most. `app:backup` is text to type. */
	can: readonly Can[];
	/** The words of terms.ts that stand on the page. */
	words: readonly Term[];
	/** A page of docs/guide, without its ending. */
	guide: string;
}

/** The parts of a title around what changes. */
const fixed = (title: string): string[] => title.split(/<[^>]*>/);
/** Whether the title of a panel is the one of a section, where <> stands for any words. "Contacts: Got through" is a part of "Contacts". */
export function fits(title: string, shown: string): boolean {
	const parts = fixed(title).map((p) => p.replace(/[$()*+.?[\\\]^{|}]/g, '\\$&'));
	return new RegExp(`^${parts.join('.+')}(: .+)?$`, 's').test(shown);
}
/** The place of the section with this title, or -1. More fixed words win: "Its routers" is no "<Address>". */
export const sectionAt = (sections: readonly Section[], shown: string): number =>
	sections.reduce((best, { title }, i) => {
		const words = (t: string | undefined): number => (t ? fixed(t).join('').length : -1);
		return fits(title, shown) && words(title) > words(sections[best]?.title) ? i : best;
	}, -1);
/** The title in the help: "A circuit over time". */
export const plain = (title: string): string => title.replace(/[<>]/g, '');

const GUIDE = 'https://github.com/robert-patrick-texas/flo/blob/main/docs/guide/';
export const guideHref = (page: string): string => `${GUIDE}${page}.md`;
