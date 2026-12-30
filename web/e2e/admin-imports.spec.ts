/** Importing a file: nothing changes before a person has seen the plan. */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { sent } from './admin.ts';
import { accessible, open, says } from './open.ts';

type Schema = components['schemas'];
const PLAN: Schema['ImportPlan'] = {
	added: 1,
	changed: 1,
	removed: 1,
	same: 40,
	rows: [
		{ change: 'added', object: '192.0.2.0/25', line: 2, after: { site: 'S01' } },
		{
			change: 'changed',
			object: '192.0.2.128/25',
			line: 3,
			before: { site: 'S01' },
			after: { site: 'S02' }
		},
		{ change: 'removed', object: '198.51.100.0/24', before: { site: 'S03' } }
	],
	mistakes: [],
	questions: [],
	effect: {
		summary: '3 ranges change.',
		bytes_day: 1e9,
		share_day: 0.01,
		warnings: [],
		used_by: []
	}
};
const made = (more: Partial<Schema['Import']>): Schema['Import'] => ({
	id: 12,
	kind: 'ranges',
	name: 'ranges.csv',
	state: 'planned',
	at: '2026-12-26T14:00:00Z',
	by: 'Example Admin',
	source: { kind: 'source', id: '100', name: 'CSV' },
	plan: PLAN,
	...more
});
const choose = (page: Page, name: string, content: Buffer | string) =>
	page
		.locator('input[type=file]')
		.setInputFiles({ name, mimeType: 'text/csv', buffer: Buffer.from(content) });

test('a file goes to its plan, and only a yes applies it', async ({ page }) => {
	const files = sent(page, 'POST', '/imports');
	const yes = sent(page, 'POST', '/imports/42/apply');
	await says(page, '/imports/42', made({ id: 42 }));
	await says(page, '/imports/42/apply', made({ id: 42, state: 'applied' }));
	await open(page, '/admin/imports?kind=ranges');
	await page.getByRole('button', { name: 'Check the file' }).click();
	await expect(page.getByText('Choose a file first.')).toBeVisible();
	await choose(page, 'ranges.csv', 'prefix,site\n192.0.2.0/25,S01\n');
	await page.getByRole('button', { name: 'Check the file' }).click();
	await expect(page).toHaveURL(/\/admin\/imports\/42$/);
	expect(files[0]?.body).toEqual({
		kind: 'ranges',
		name: 'ranges.csv',
		content: 'prefix,site\n192.0.2.0/25,S01\n'
	});
	const table = page.getByRole('region', { name: 'Changes' });
	await expect(table).toContainText('site: S02, was S01');
	await expect(page.locator('dt', { hasText: 'Removed' }).locator('..')).toContainText('1');
	await accessible(page);
	expect(yes).toHaveLength(0);
	await page.getByRole('button', { name: 'Apply this import' }).click();
	await expect(page.getByText('ranges.csv is applied: 3 changes.')).toBeVisible();
	expect(yes[0]?.body).toEqual({});
});

test('text that is not UTF-8 is not sent', async ({ page }) => {
	const files = sent(page, 'POST', '/imports');
	await open(page, '/admin/imports');
	await choose(page, 'old.csv', Buffer.from([0x5a, 0xfc, 0x72]));
	await page.getByRole('button', { name: 'Check the file' }).click();
	await expect(page.getByRole('alert')).toContainText('This file is not UTF-8.');
	expect(files).toHaveLength(0);
	await accessible(page);
});

test('mistakes have their lines, and nothing can be applied', async ({ page }) => {
	await says(
		page,
		'/imports/12',
		made({
			state: 'refused',
			plan: {
				...PLAN,
				mistakes: [
					{ line: 7, field: 'site', message: 'There is no site S77.' },
					{ line: 3, field: 'prefix', message: '192.0.2.300 is no address.' }
				]
			}
		})
	);
	await open(page, '/admin/imports/12');
	await expect(page.getByRole('heading', { name: '2 mistakes' })).toBeVisible();
	await expect(page.getByRole('row', { name: /^7/ })).toContainText('There is no site S77.');
	await expect(page.getByRole('button', { name: 'Apply this import' })).toHaveCount(0);
	await accessible(page);
});

test('an import that removes much needs a look, and edits stay unless someone says so', async ({
	page
}) => {
	const yes = sent(page, 'POST', '/imports/12/apply');
	await says(
		page,
		'/imports/12',
		made({
			needs_approval: 'It would remove 8% of the ranges.',
			plan: {
				...PLAN,
				questions: [
					{
						id: 1,
						kind: 'range',
						object: '192.0.2.0/25',
						field: 'site',
						winner: 'CSV',
						winner_value: 'S01',
						loser: 'Infoblox',
						loser_value: 'S02',
						first_at: '2026-12-20T00:00:00Z',
						accepted: false
					}
				]
			}
		})
	);
	await open(page, '/admin/imports/12');
	const apply = page.getByRole('button', { name: 'Apply this import' });
	await expect(apply).toBeDisabled();
	await expect(page.getByText('It would remove 8% of the ranges.')).toBeVisible();
	await page.getByLabel('I looked at this. Go on.').check();
	await page.getByLabel('Replace the edits made in flo too').check();
	await apply.click();
	await expect.poll(() => yes[0]?.body).toEqual({ replace_edits: true });
});

test('the page waits while flo reads the file', async ({ page }) => {
	let asked = 0;
	await page.route('**/api/v1/imports/12', (route) =>
		route.fulfill({
			json: ++asked < 3 ? { ...made({ state: 'checking' }), plan: undefined } : made({})
		})
	);
	await open(page, '/admin/imports/12');
	await expect(page.getByText('Checking')).toBeVisible();
	await expect(page.getByRole('button', { name: 'Apply this import' })).toBeVisible({
		timeout: 8000
	});
	expect(asked).toBe(3);
});

test('an applied import can be taken back', async ({ page }) => {
	const back = sent(page, 'POST', '/imports/12/rollback');
	await says(
		page,
		'/imports/12',
		made({ state: 'applied', applied_at: '2026-12-26T14:05:00Z', settings_version: 412 })
	);
	await open(page, '/admin/imports/12');
	await expect(page.getByText('as version 412 of the settings')).toBeVisible();
	await page.getByRole('button', { name: 'Take it back' }).click();
	await page.getByRole('dialog').getByRole('button', { name: 'Take back' }).click();
	await expect(page.getByText('ranges.csv is taken back.')).toBeVisible();
	expect(back).toHaveLength(1);
});

test('names of hosts are in no version, so nobody can take them back', async ({ page }) => {
	const applied_at = '2026-12-26T14:05:00Z';
	await says(page, '/imports/12', made({ kind: 'hosts', state: 'applied', applied_at }));
	await open(page, '/admin/imports/12');
	await expect(page.getByRole('region', { name: 'Changes' })).toBeVisible();
	await expect(page.getByRole('button', { name: 'Take it back' })).toHaveCount(0);
});

test('a file that takes long can be looked at again', async ({ page }) => {
	let state: Schema['Import']['state'] = 'checking';
	await page.route('**/api/v1/imports/12', (route) => route.fulfill({ json: made({ state }) }));
	await open(page, '/admin/imports/12');
	const again = page.getByRole('button', { name: 'Look again' });
	await expect(async () => {
		await page.clock.fastForward(1000);
		await expect(again).toBeVisible({ timeout: 20 });
	}).toPass({ intervals: [0], timeout: 60_000 });
	state = 'planned';
	await again.click();
	await expect(page.getByRole('region', { name: 'Changes' })).toBeVisible();
});

test('a plan that changes nothing cannot be applied, and nobody has to answer a look', async ({
	page
}) => {
	const look = made({ needs_approval: '' });
	await says(page, '/imports?*', {
		items: [look, { ...look, id: 13, name: 'large.csv', needs_approval: 'It is large.' }],
		total: 2
	});
	await says(page, '/imports/12', {
		...look,
		plan: { ...PLAN, added: 0, changed: 0, removed: 0, rows: [] }
	});
	await open(page, '/admin/imports');
	await expect(page.getByText('One import waits for a yes.')).toBeVisible();
	await expect(page.getByRole('row', { name: /ranges.csv/ })).toContainText('Planned');
	await page.getByRole('link', { name: 'ranges.csv' }).click();
	await expect(page.getByText('This file changes nothing.')).toBeVisible();
	await expect(page.getByRole('button', { name: 'Apply this import' })).toBeDisabled();
});
