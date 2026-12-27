import { expect, it } from 'vitest';
import { SECONDS, Turns } from './turns.svelte.ts';

const wait = (t: Turns, seconds: number): void => {
	for (let i = 0; i < seconds; i++) t.tick();
};

it('turns every 20 seconds, and makes the next page a little before', () => {
	const t = new Turns(() => 3);
	wait(t, SECONDS - 7);
	expect([t.at, t.next]).toEqual([0, -1]);
	wait(t, 6);
	expect([t.at, t.next]).toEqual([0, 1]);
	wait(t, 1);
	expect([t.at, t.next]).toEqual([1, -1]);
	wait(t, 2 * SECONDS - 1);
	expect([t.at, t.next, t.round]).toEqual([2, 0, 0]);
	wait(t, 1);
	expect([t.at, t.round]).toEqual([0, 1]);
});

it('stays while it is paused, and a page that someone chose stays for its whole time', () => {
	const t = new Turns(() => 3);
	t.pause();
	wait(t, 100);
	expect([t.at, t.next]).toEqual([0, -1]);
	t.go(-1);
	expect(t.at).toBe(2);
	t.pause();
	wait(t, SECONDS - 1);
	expect(t.at).toBe(2);
	t.go(1);
	wait(t, SECONDS - 1);
	expect(t.at).toBe(0);
});

it('never turns one page, and keeps a page when the window has fewer of them', () => {
	let count = 1;
	const t = new Turns(() => count);
	wait(t, 100);
	expect([t.at, t.next, t.turn]).toEqual([0, -1, 0]);
	count = 4;
	t.go(1);
	t.go(1);
	t.go(1);
	count = 2;
	expect(t.at).toBe(1);
	count = 0;
	expect([t.at, t.next, t.round]).toEqual([0, -1, 0]);
});
