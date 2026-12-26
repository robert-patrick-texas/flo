/** The private terms of this tab, behind short keys. They end with the tab. terms.ts says why. */
import type { Choice } from './terms.ts';

const PLACE = 'flo.own';
const WHOSE = 'flo.own.of';
const MOST = 200;
type Kept = [string, Choice[]][];

function all(store: Storage): Kept {
	try {
		const found: unknown = JSON.parse(store.getItem(PLACE) ?? '[]');
		return Array.isArray(found) ? (found as Kept) : [];
	} catch {
		return [];
	}
}

/** The same terms get the same key, so that Back finds them and the list stays short. */
export function keep(choices: Choice[], store: Storage = sessionStorage): string {
	const list = all(store);
	const text = JSON.stringify(choices);
	const known = list.find(([, c]) => JSON.stringify(c) === text);
	if (known) return known[0];
	const key = Array.from(crypto.getRandomValues(new Uint8Array(6)), (b) =>
		(b % 36).toString(36)
	).join('');
	store.setItem(PLACE, JSON.stringify([...list.slice(1 - MOST), [key, choices]]));
	return key;
}

export const find = (key: string, store: Storage = sessionStorage): Choice[] | null =>
	all(store).find(([k]) => k === key)?.[1] ?? null;

/** After signing out nothing of it stays. */
export function forget(store: Storage = sessionStorage): void {
	store.removeItem(PLACE);
	store.removeItem(WHOSE);
}

/**
 * A session can end by itself. The same person then finds the selection again, and another one does not. Gives whether it is
 * another one.
 */
export function belongTo(who: string, store: Storage = sessionStorage): boolean {
	if (store.getItem(WHOSE) === who) return false;
	forget(store);
	store.setItem(WHOSE, who);
	return true;
}
