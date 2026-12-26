/** The motion of the time chart: after a click the bands move to their new values, and a new newest point slides in. */
import { untrack } from 'svelte';
import { cubicOut } from 'svelte/easing';
import { prefersReducedMotion, Tween } from 'svelte/motion';
import type { Band, Series } from './series.ts';

const CHANGE = 240;
const SLIDE = 600;
type Flat = (number | null)[];

/** A point without data does not move: it is gone at once. */
export const between =
	(a: Flat, b: Flat) =>
	(t: number): Flat =>
		a.length !== b.length || t === 1
			? b
			: b.map((v, i) => {
					const u = a[i];
					return v === null || u == null ? v : u + (v - u) * t;
				});

/** Call it while a component starts. `wide` is the width of the drawing. */
export function motion(series: () => Series, wide: () => number) {
	const flat = $derived(series().bands.flatMap((b) => [...b.in, ...b.out]));
	const values = new Tween<Flat>(
		untrack(() => flat),
		{ duration: CHANGE, easing: cubicOut, interpolate: between }
	);
	const slide = new Tween(0, { duration: SLIDE, easing: cubicOut });
	let shown = untrack(() => ({ start: series().start, n: series().n }));

	$effect(() => {
		const { start, n, step } = series();
		const still = prefersReducedMotion.current;
		const same = start === shown.start && n === shown.n;
		const newest = start - shown.start === step && n === shown.n;
		shown = { start, n };
		// Another period is drawn at once: its points are other moments.
		void values.set(flat, { duration: same && !still ? CHANGE : 0 });
		if (!newest || still) return;
		untrack(() => {
			void slide.set(wide() / Math.max(1, n - 1), { duration: 0 });
			void slide.set(0);
		});
	});

	const bands = $derived.by((): Band[] => {
		const now = values.current;
		const { bands, n } = series();
		if (now.length !== flat.length) return bands;
		return bands.map((b, k) => ({
			...b,
			in: now.slice(k * 2 * n, (k * 2 + 1) * n),
			out: now.slice((k * 2 + 1) * n, (k * 2 + 2) * n)
		}));
	});
	return {
		get bands() {
			return bands;
		},
		get slide() {
			return slide.current;
		}
	};
}
