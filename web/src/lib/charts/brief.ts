/** Names for places with little room. Two different names never look the same. */
const MARK = '…';

/** Where names that begin alike part: at the start of the word, or of the part of an address, that is not the same. */
function part(names: readonly string[]): number {
	const [first = ''] = names;
	const most = Math.min(...names.map((n) => n.length)) - 1;
	let same = 0;
	while (same < most && names.every((n) => n[same] === first[same])) same++;
	return first.slice(0, same).search(/[^\s.:/-]*$/) || same;
}

/** Names that look the same lose what they share, and are cut again. */
function apart(names: readonly string[], cut: readonly string[], most: number): string[] {
	return names.map((name, i) => {
		const alike = [...new Set(names.filter((_, k) => cut[k] === cut[i]))];
		if (alike.length === 1) return cut[i] ?? name;
		const from = part(alike);
		const ends = alike.map((n) => n.slice(from));
		const end = brief(ends, most)[alike.indexOf(name)] ?? '';
		return from === 0 || end.startsWith(MARK) ? end : MARK + end;
	});
}

/** At most `most` letters each, and the marks. */
export function brief(names: readonly string[], most: number): string[] {
	let cut = names.map((n) => (n.length > most + 1 ? n.slice(0, most).trimEnd() + MARK : n));
	// Ends can be the same after other beginnings, so once is not enough.
	for (let round = 0; round < 3; round++) cut = apart(names, cut, most);
	return cut;
}

/** "s01-ws-010.example.com" is "s01-ws-010". An address stays whole. */
export const hostOnly = (name: string): string => name.replace(/^([a-z][\w-]*)\..*$/i, '$1');
