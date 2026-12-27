import { expect, test } from 'vitest';
import { rebase } from './rebase.ts';

const began = { name: 'A', note: 'old', ranges: ['192.0.2.0/25', '192.0.2.128/26'], enabled: true };

test('what only the other person changed stays', () => {
	const newest = { ...began, ranges: ['192.0.2.0/25', '203.0.113.0/28'], enabled: false };
	expect(rebase(began, { ...began, note: 'mine' }, newest)).toEqual({ ...newest, note: 'mine' });
	expect(rebase(began, began, newest)).toEqual(newest);
});

test('two people add to one list, and take away from it', () => {
	const mine = { ...began, ranges: ['192.0.2.128/26', '198.51.100.0/24'] };
	const newest = { ...began, ranges: [...began.ranges, '203.0.113.0/28'] };
	expect(rebase(began, mine, newest).ranges).toEqual([
		'192.0.2.128/26',
		'203.0.113.0/28',
		'198.51.100.0/24'
	]);
	// Both wrote the same one.
	expect(rebase(began, newest, newest).ranges).toEqual(newest.ranges);
});

test('a rule that changed takes the place of the old one, beside a new rule of the other person', () => {
	const [a, b, c, d] = [{ ports: ['1'] }, { ports: ['2'] }, { ports: ['2', '3'] }, { dscp: [46] }];
	expect(rebase([a, b], [a, c], [a, b, d])).toEqual([a, d, c]);
});

test('members of a group come together, also where there was no list yet', () => {
	type Members = { labels?: number[]; sites?: number[]; enterprise?: boolean };
	const none: Members = {};
	expect(rebase(none, { labels: [1] }, { labels: [2], sites: [3] })).toEqual({
		labels: [2, 1],
		sites: [3]
	});
	const with1: Members = { labels: [1], enterprise: true };
	expect(rebase(with1, {}, { ...with1, sites: [3] })).toEqual({ labels: [], sites: [3] });
});

test('where both wrote another word, this person has the last one', () => {
	expect(rebase('A', 'B', 'C')).toBe('B');
	expect(rebase<number | null>(null, 7, 8)).toBe(7);
	expect(rebase<number | null>(5, null, 5)).toBe(null);
});
