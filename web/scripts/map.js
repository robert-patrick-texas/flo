/**
 * Makes src/lib/charts/us.json, the land of the map of sites:  node scripts/map.js
 *
 * The outline and the borders of the 48 states come from us-atlas (ISC), whose shapes are those of the US Census
 * Bureau, in the projection that src/lib/charts/albers.ts repeats for the sites.
 */
import { readFileSync, writeFileSync } from 'node:fs';
import { mesh } from 'topojson-client';

const OFF_THE_LAND = new Set(['02', '15', '60', '66', '69', '72', '78']); // Alaska, Hawaii and the islands
const LEAST_ISLAND = 12;
const TOLERANCE = 0.45;

/** Drops the points that are closer than `tolerance` to the line between their neighbors (Douglas-Peucker). */
export function thin(line, tolerance) {
	const keep = new Uint8Array(line.length);
	keep[0] = keep[line.length - 1] = 1;
	const todo = [[0, line.length - 1]];
	while (todo.length > 0) {
		const [a, b] = todo.pop();
		const [ax, ay] = line[a];
		const dx = line[b][0] - ax;
		const dy = line[b][1] - ay;
		const long = Math.hypot(dx, dy);
		let most = tolerance;
		let at = -1;
		for (let i = a + 1; i < b; i++) {
			const [x, y] = [line[i][0] - ax, line[i][1] - ay];
			const far = long < 1e-6 ? Math.hypot(x, y) : Math.abs(x * dy - y * dx) / long;
			if (far > most) [most, at] = [far, i];
		}
		if (at < 0) continue;
		keep[at] = 1;
		todo.push([a, at], [at, b]);
	}
	return line.filter((_, i) => keep[i]);
}

const area = (ring) =>
	Math.abs(
		ring.reduce((sum, [x, y], i) => {
			const [p, q] = ring[(i + 1) % ring.length];
			return sum + x * q - p * y;
		}, 0) / 2
	);
const path = (lines, end) =>
	lines
		.map((l) => 'M' + l.map((p) => p.map((v) => +v.toFixed(1)).join(',')).join('L') + end)
		.join('');

function main() {
	const file = new URL('../node_modules/us-atlas/states-albers-10m.json', import.meta.url);
	const us = JSON.parse(readFileSync(file, 'utf8'));
	const states = {
		type: 'GeometryCollection',
		geometries: us.objects.states.geometries.filter((g) => !OFF_THE_LAND.has(g.id))
	};
	const lines = (inside) =>
		mesh(us, states, (a, b) => (a !== b) === inside).coordinates.map((l) => thin(l, TOLERANCE));
	const land = lines(false).filter((ring) => area(ring) > LEAST_ISLAND);
	const out = { land: path(land, 'Z'), borders: path(lines(true), '') };
	writeFileSync(new URL('../src/lib/charts/us.json', import.meta.url), JSON.stringify(out) + '\n');
}

if (import.meta.url === `file://${process.argv[1]}`) main();
