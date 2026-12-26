import { expect, test } from 'vitest';
// @ts-expect-error d3-geo has no types, and only this test uses it
import { geoAlbersUsa } from 'd3-geo';
import { project } from './albers.ts';

const d3 = (
	geoAlbersUsa as () => { scale(n: number): { translate(p: number[]): (p: number[]) => number[] } }
)()
	.scale(1300)
	.translate([487.5, 305]);

test('a site stands where the outline has its state', () => {
	for (const place of [
		[-122.4, 47.6],
		[-80.2, 25.8],
		[-69.8, 44.3],
		[-98.5, 29.4],
		[-93.6, 41.6]
	] as const) {
		const [x, y] = d3([...place]) as [number, number];
		const own = project(place[0], place[1])!;
		expect(own.x).toBeCloseTo(x, 3);
		expect(own.y).toBeCloseTo(y, 3);
	}
});

test('a site off the map is said to be off it', () => {
	expect(project(-157.8, 21.3)).toBeNull();
	expect(project(2.35, 48.9)).toBeNull();
	expect(project(-149.9, 61.2)).toBeNull();
});
