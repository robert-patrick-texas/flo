/** The projection of the map: Albers with equal areas, as us-atlas draws its states (geoAlbers of d3, scale 1300). */
const RAD = Math.PI / 180;
const P1 = Math.sin(29.5 * RAD);
const N = (P1 + Math.sin(45.5 * RAD)) / 2;
const C = 1 + P1 * (2 * N - P1);
const R0 = Math.sqrt(C) / N;
const SCALE = 1300;

function raw(longitude: number, latitude: number): [number, number] {
	const r = Math.sqrt(C - 2 * N * Math.sin(latitude * RAD)) / N;
	const a = longitude * RAD * N;
	return [r * Math.sin(a), R0 - r * Math.cos(a)];
}
const CENTER = raw(-0.6, 38.7);

export const LAND = { x: 22, y: 4, width: 938, height: 592 };

/** null: not on the land that the map shows. */
export function project(longitude: number, latitude: number): { x: number; y: number } | null {
	const [px, py] = raw(longitude + 96, latitude);
	const x = 487.5 + SCALE * (px - CENTER[0]);
	const y = 305 - SCALE * (py - CENTER[1]);
	const inside = x > LAND.x && x < LAND.x + LAND.width && y > LAND.y && y < LAND.y + LAND.height;
	return inside && Math.abs(longitude + 96) < 40 ? { x, y } : null;
}
