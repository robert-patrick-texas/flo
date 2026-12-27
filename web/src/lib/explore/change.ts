/** How much a row changed. A part of it that is not known makes the change not known. */
import type { Ranked } from '../charts/series.ts';
import { percent, whole, type Measure, type Value } from '../format.ts';

export interface Change {
	now: number | null;
	was: number | null;
	/** null: not known. */
	by: number | null;
	/** Of the other period. Infinity: it had nothing then. null: not known, or nothing in both. */
	share: number | null;
}

export const changeOf = (r: Ranked, measure?: Measure): Change =>
	changeBetween(whole(r, measure), r.before && whole(r.before, measure));

export function changeBetween(a: Value, b: Value): Change {
	const [now, was] = [a ?? null, b ?? null];
	const by = now === null || was === null ? null : now - was;
	const share = by === null || was === null ? null : was > 0 ? by / was : by > 0 ? Infinity : null;
	return { now, was, by, share };
}

/** "↑ 326%", "↓ 12%", "new": the words of charts/Changed.svelte, which stands beside it. */
export function shareWords({ by, share }: Change): string {
	if (by === null) return 'not known';
	if (share === null || by === 0) return 'no change';
	if (share === Infinity) return 'new';
	return `${by < 0 ? '↓' : '↑'} ${percent(Math.abs(share))}`;
}
