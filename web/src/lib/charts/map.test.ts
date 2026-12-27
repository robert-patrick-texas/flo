import { expect, test } from 'vitest';
import { labelsOf, next, spotsOf, type MapSite } from './map.ts';

const site = (id: string, longitude: number | null, latitude: number, value = 1): MapSite => ({
	id,
	name: id,
	kind: 'field',
	longitude,
	latitude,
	value
});
const west = site('S1', -120, 40, 100);
const middle = site('S2', -100, 40, 25);
const east = site('S3', -80, 40, 1);
const south = site('S4', -100, 31, 1);

test('a site off the map is given back, never dropped', () => {
	const { on, off } = spotsOf([west, site('S9', null, 0), site('S8', -157, 21)], 1);
	expect(on.map((s) => s.id)).toEqual(['S1']);
	expect(off.map((s) => s.id)).toEqual(['S9', 'S8']);
});

test('the area of a circle is its traffic', () => {
	const { on } = spotsOf([west, middle], 1);
	expect((on[0]!.r - 2.6) / (on[1]!.r - 2.6)).toBeCloseTo(2);
});

test('an arrow key goes to the next site that way', () => {
	const { on } = spotsOf([west, middle, east, south], 1);
	const at = (id: string) => on.find((s) => s.id === id)!;
	expect(next(on, at('S1'), 'ArrowRight')?.id).toBe('S2');
	expect(next(on, at('S2'), 'ArrowRight')?.id).toBe('S3');
	expect(next(on, at('S2'), 'ArrowDown')?.id).toBe('S4');
	expect(next(on, at('S1'), 'ArrowLeft')).toBeNull();
	expect(next(on, at('S1'), 'a')).toBeNull();
});

test('names do not lie on each other or outside the frame', () => {
	const crowd = Array.from({ length: 30 }, (_, i) => site(`S${i}`, -100 + (i % 6), 40 + i / 6, 50));
	const { on } = spotsOf(crowd, 1);
	const labels = labelsOf(on, 8, 1, [], [22, 4, 960, 596]);
	expect(labels.length).toBeLessThanOrEqual(8);
	expect(labelsOf(on, 8, 1, ['S3'], [22, 4, 960, 596]).map((l) => l.id)).toEqual(['S3']);
	expect(labelsOf(on, 8, 1, [], [0, 0, 1, 1])).toEqual([]);
	// The site that the keyboard is on has its name first, however small it is.
	const [here, ...others] = labelsOf(on, 8, 1, [], [22, 4, 960, 596], 'S29');
	expect(here).toMatchObject({ id: 'S29', strong: true });
	expect(others.map((l) => l.id)).not.toContain('S29');
});

test('a site without data can be told from one without traffic', () => {
	const { on } = spotsOf(
		[west, site('S5', -90, 40, 0), { ...site('S6', -91, 41), value: null }],
		1
	);
	const r = (id: string) => on.find((s) => s.id === id)!.r;
	expect(r('S6')).toBeGreaterThan(r('S5'));
});
