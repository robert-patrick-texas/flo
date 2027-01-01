/** Imports that wait or failed, as the API gives them. */
import type { Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { says } from './open.ts';

type Import = components['schemas']['Import'];
/** Two files: one that would replace what somebody typed, and one with a mistake. */
export async function imports(page: Page): Promise<void> {
	const effect = {
		summary: '1 range changes.',
		bytes_day: 1e9,
		share_day: 0.01,
		warnings: [],
		used_by: []
	};
	const change = {
		change: 'changed' as const,
		object: '192.0.2.0/25',
		line: 2,
		before: { site: 'S01' },
		after: { site: 'S02' }
	};
	const file: Import = {
		id: 12,
		kind: 'ranges',
		name: 'ranges.csv',
		state: 'planned',
		at: '2026-12-26T14:00:00Z',
		by: 'Example Admin',
		source: { kind: 'source', id: '100', name: 'CSV' },
		plan: {
			added: 0,
			changed: 1,
			removed: 0,
			same: 40,
			rows: [change],
			mistakes: [],
			questions: [],
			effect
		}
	};
	const edit = {
		id: 1,
		object: '192.0.2.0/25',
		field: 'site',
		winner: 'CSV',
		winner_value: 'S01',
		loser: 'CSV',
		loser_value: 'S02',
		first_at: '2026-12-20T00:00:00Z',
		accepted: false
	};
	const mistake = { line: 7, field: 'site', message: 'There is no site S77.' };
	if (!file.plan) return;
	await says(page, '/imports/12', { ...file, plan: { ...file.plan, questions: [edit] } });
	await says(page, '/imports/13', {
		...file,
		state: 'refused',
		plan: { ...file.plan, mistakes: [mistake] }
	});
}
