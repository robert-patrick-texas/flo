/** When a circuit is full. One place, so that a page, a wall and a list say the same. */
export const NEARLY = 0.8;
export const FULL = 0.95;
export type Load = 'fine' | 'nearly' | 'full';

/** It judges the rounded number that the page shows, so that "80%" is never without its mark. */
export function load(share: number): Load {
	const shown = Math.round(share * 100) / 100;
	return shown >= FULL ? 'full' : shown >= NEARLY ? 'nearly' : 'fine';
}
export const SIGN: Record<Load, string> = { fine: '', nearly: '●', full: '▲' };
