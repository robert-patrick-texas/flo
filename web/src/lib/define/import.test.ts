import { expect, test } from 'vitest';
import { planned, rowWords, type Import } from './import.ts';

const at = (state: Import['state']): Import => ({
	id: 42,
	kind: 'labels',
	name: 'labels.csv',
	source: { kind: 'range', id: '1', name: 'CSV' },
	state,
	at: '2026-12-26T14:00:00Z',
	by: 'Example Admin'
});

test('it asks until the plan is there, and gives up in the end', async () => {
	const states: Import['state'][] = ['checking', 'checking', 'planned'];
	const quick = () => Promise.resolve();
	let asked = 0;
	const ask = () => Promise.resolve(at(states[asked++] ?? 'checking'));
	expect((await planned(at('checking'), ask, quick, () => 0)).state).toBe('planned');
	expect(asked).toBe(3);
	let clock = 0;
	await expect(planned(at('checking'), ask, quick, () => (clock += 60_000))).rejects.toThrow(
		'still checking'
	);
});

test('a row in words', () => {
	expect(rowWords({ code: 'ops', parent: '' })).toBe('code: ops, parent: nothing');
	expect(rowWords(undefined)).toBe('');
});
