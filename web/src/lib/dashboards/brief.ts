/** Names for the ends of a picture with little room. Two different names never look the same. */
const MARK = '…';

/** At most `most` letters each, and one for the mark. Where two would begin alike, the end of the name says which one it is. */
export function brief(names: readonly string[], most: number): string[] {
	const start = names.map((n) => (n.length > most + 1 ? n.slice(0, most).trimEnd() + MARK : n));
	return start.map((s, i) => {
		const name = names[i] ?? s;
		const alone = start.indexOf(s) === i && start.lastIndexOf(s) === i;
		return alone || s === name ? s : MARK + name.slice(-most).trimStart();
	});
}

/** "s01-ws-010.example.com" is "s01-ws-010". An address stays whole. */
export const hostOnly = (name: string): string => name.replace(/^([a-z][\w-]*)\..*$/i, '$1');
