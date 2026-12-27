import { expect, test } from 'vitest';
import { Draft } from './draft.svelte.ts';
import type { Panel } from './looks.ts';

const panel = (id: string): Panel => ({ id, title: id, visual: 'text', width: 6, height: 2 });
const draft = (): Draft =>
	new Draft({
		name: 'A',
		shared: false,
		content: { focus: { time: { last: '1h' } }, panels: ['p1', 'p2', 'p3'].map(panel) }
	});
const order = (d: Draft): string => d.panels.map((p) => p.id).join(' ');

test('a panel moves to its new place, and never past an end', () => {
	const d = draft();
	d.move('p1', 2);
	expect(order(d)).toBe('p2 p3 p1');
	d.move('p1', 9);
	expect(order(d)).toBe('p2 p3 p1');
	d.move('p1', -4);
	expect(order(d)).toBe('p1 p2 p3');
	expect(d.said).toBe('p1: place 1 of 3.');
});

test('every step can be undone, and typing a title is one step', () => {
	const d = draft();
	for (const title of ['N', 'Ne', 'New']) d.update({ ...panel('p1'), title }, 'title p1');
	d.remove('p2');
	expect(order(d)).toBe('p1 p3');
	d.undo();
	expect(order(d)).toBe('p1 p2 p3');
	expect(d.panels[0]?.title).toBe('New');
	d.undo();
	expect(d.panels[0]?.title).toBe('p1');
	expect(d.canUndo).toBe(false);
	d.undo();
	expect(order(d)).toBe('p1 p2 p3');
});

test('the way back has a limit', () => {
	const d = draft();
	for (let i = 0; i < 80; i++) d.move('p1', i % 2 === 0 ? 1 : 0);
	let steps = 0;
	while (d.canUndo) {
		d.undo();
		steps++;
	}
	expect(steps).toBe(50);
});

test('a size stays inside the grid', () => {
	const d = draft();
	d.resize('p1', 40, 0);
	expect(d.panels[0]).toMatchObject({ width: 12, height: 1 });
});

test('each drag of a corner is a step, and so is each choice in the form', () => {
	const d = draft();
	d.resize('p1', 4, 2);
	d.resize('p1', 3, 2);
	d.undo();
	expect(d.panels[0]?.width).toBe(4);
	// Holding an arrow key is one step.
	for (const width of [5, 6, 7]) d.resize('p1', width, 2, 'key');
	d.undo();
	expect(d.panels[0]?.width).toBe(4);
});

test('it knows whether something is not saved', () => {
	const d = draft();
	expect(d.dirty).toBe(false);
	d.name = 'B';
	expect(d.dirty).toBe(true);
	d.settle();
	expect(d.dirty).toBe(false);
	d.move('p1', 1);
	d.undo();
	expect(d.dirty).toBe(false);
});

test('a copy stands behind its panel with an ID of its own, and 40 panels are enough', () => {
	const d = draft();
	d.copy('p1');
	expect(order(d)).toBe('p1 p4 p2 p3');
	expect(d.chosen).toBe('p4');
	for (let i = 0; i < 60; i++) d.add('bars');
	expect(d.panels).toHaveLength(40);
	expect(new Set(d.panels.map((p) => p.id)).size).toBe(40);
	expect(d.full).toBe(true);
	d.copy('p1');
	expect(d.panels).toHaveLength(40);
});
