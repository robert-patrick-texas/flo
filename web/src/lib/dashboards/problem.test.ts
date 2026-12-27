import { expect, test } from 'vitest';
import { ApiProblem } from '../api/client.ts';
import type { Panel } from './looks.ts';
import { inPanels } from './problem.ts';

const panels = ['First', 'Second'].map((title, i): Panel => ({
	id: `p${i + 1}`,
	title,
	visual: 'text',
	width: 6,
	height: 2
}));
const refused = (field: string): ApiProblem =>
	new ApiProblem({
		code: 'bad_value',
		status: 422,
		title: 'Not saved.',
		next: 'Change it.',
		fields: [{ field, message: 'is missing' }]
	});

test('a mistake in a panel names the panel, and the others stay', () => {
	const one = inPanels(refused('content.panels.1.query.time'), panels);
	expect(one.id).toBe('p2');
	expect(one.problem.problem.fields?.[0]?.message).toBe('Panel 2, Second: is missing');
	for (const field of ['name', 'content.panels.9.id']) {
		const other = inPanels(refused(field), panels);
		expect(other.id).toBeUndefined();
		expect(other.problem.problem.fields?.[0]?.message).toBe('is missing');
	}
});
