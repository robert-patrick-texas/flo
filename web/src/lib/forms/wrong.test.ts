import { expect, test } from 'vitest';
import { ApiProblem } from '../api/client.ts';
import { Wrong } from './wrong.svelte.ts';

const fail = (fields?: { field: string; message: string }[]) => async (): Promise<void> => {
	throw new ApiProblem({
		code: 'invalid',
		status: 422,
		title: 'Wrong.',
		next: 'Correct it.',
		...(fields ? { fields } : {})
	});
};

test('a mistake stands beside its field, and is said once', async () => {
	const w = new Wrong();
	w.of('name');
	w.of('rules');
	expect(
		await w.during(
			fail([
				{ field: 'name', message: 'Too long.' },
				{ field: 'rules.0.ports', message: 'No port.' }
			])
		)
	).toBe(false);
	expect(w.of('name')).toBe('Too long.');
	expect(w.of('rules')).toBe('No port.');
	expect(w.rest).toBeUndefined();
});

test('a mistake without a place in the form is said above the buttons', async () => {
	const w = new Wrong();
	await w.during(fail([{ field: 'hidden', message: 'Not possible.' }]));
	expect(w.rest).toBe('Not possible.');
	await w.during(fail());
	expect(w.rest).toBe('Wrong. Correct it.');
	expect(await w.during(async () => {})).toBe(true);
	expect(w.rest).toBeUndefined();
});
