/** CSV files of labels and organizations: the plan first, then the change. */
import { expect, test, type Page } from '@playwright/test';
import { alter, type Json } from './define.ts';
import { accessible, open } from './open.ts';

const effect = {
	summary: '15 changes.',
	warnings: [],
	used_by: [],
	bytes_day: null,
	share_day: null
};
const plan = {
	added: 12,
	changed: 3,
	removed: 0,
	same: 1840,
	rows: [{ line: 14, change: 'added', object: 'ops-lab', after: { name: 'Laboratory' } }],
	mistakes: [],
	questions: [
		{
			id: 1,
			kind: 'organization',
			object: 'ops',
			field: 'name',
			winner: 'flo',
			winner_value: 'Operations',
			loser: 'CSV',
			loser_value: 'Field work',
			first_at: '2026-12-20T00:00:00Z',
			accepted: false
		}
	],
	effect
};
const mistake = {
	line: 14,
	field: 'range',
	message: '192.0.2.5/25 does not start a range. Did you mean 192.0.2.0/25?'
};

test('a CSV file shows its plan, asks about edits, and is applied only then', async ({ page }) => {
	const applied: unknown[] = [];
	page.on('request', (r) => {
		if (r.url().endsWith('/apply')) applied.push(r.postDataJSON());
	});
	let asked = 0;
	await page.route('**/api/v1/imports', async (route) => {
		const response = await route.fetch();
		const json = (await response.json()) as Json;
		await route.fulfill({ response, json: { ...json, state: 'checking' } });
	});
	await page.route(/\/imports\/42$/, async (route) => {
		const response = await route.fetch();
		const json = (await response.json()) as Json;
		await route.fulfill({
			response,
			json:
				asked++ === 0
					? { ...json, state: 'checking' }
					: { ...json, state: 'planned', needs_approval: 'It is a large change.', plan }
		});
	});
	await page.route(/\/imports\/42\/apply$/, async (route) => {
		const response = await route.fetch();
		await route.fulfill({
			response,
			json: { ...((await response.json()) as Json), state: 'applied' }
		});
	});
	await open(page, '/organizations');
	await page.getByRole('button', { name: 'Import CSV' }).click();
	const dialog = page.getByRole('dialog', { name: 'Import organizations' });
	await accessible(page);
	const choose = (buffer: Buffer) =>
		dialog
			.getByLabel('CSV file')
			.setInputFiles({ name: 'organizations.csv', mimeType: 'text/csv', buffer });
	await choose(Buffer.from([0x63, 0x61, 0x66, 0xe9]));
	await dialog.getByRole('button', { name: 'Check the file' }).click();
	await expect(dialog.getByRole('alert')).toContainText('not UTF-8');
	expect(asked).toBe(0);
	await choose(Buffer.from('code,name\nops,Operations\n'));
	await dialog.getByRole('button', { name: 'Check the file' }).click();
	await expect(dialog.locator('dt', { hasText: 'New' }).locator('..')).toContainText('12');
	await expect(dialog).toContainText('The first 1 of 15.');
	await accessible(page);
	const go = dialog.getByRole('button', { name: 'Apply this import' });
	await expect(go).toBeDisabled();
	expect(applied).toEqual([]);
	await dialog.getByLabel('I looked at this. Go on.').check();
	await dialog.getByLabel('Replace the edits made in flo too').check();
	await go.click();
	await expect(page.getByText(/is applied: 15 changes, 1 edit replaced\./)).toBeVisible();
	expect(applied).toEqual([{ replace_edits: true }]);
});

test('a file with mistakes names each line, and nothing can be applied', async ({ page }) => {
	await page.route('**/api/v1/imports', async (route) => {
		const response = await route.fetch();
		const json = (await response.json()) as Json;
		await route.fulfill({
			response,
			json: { ...json, state: 'refused', plan: { ...plan, rows: [], mistakes: [mistake] } }
		});
	});
	await open(page, '/labels', { scene: 'role=operator' });
	await page.getByRole('button', { name: 'Import CSV' }).click();
	const dialog = page.getByRole('dialog', { name: 'Import labels' });
	await dialog
		.getByLabel('CSV file')
		.setInputFiles({ name: 'labels.csv', mimeType: 'text/csv', buffer: Buffer.from('label\nx') });
	await dialog.getByRole('button', { name: 'Check the file' }).click();
	await expect(dialog).toContainText('Nothing of the file was taken.');
	await expect(dialog.getByRole('row').filter({ hasText: '14' })).toContainText('Did you mean');
	await expect(dialog.getByRole('button', { name: 'Apply this import' })).toHaveCount(0);
	await accessible(page);
});

test('the file of now is saved, and a failure is said', async ({ page }) => {
	await open(page, '/labels', { scene: 'role=read-only' });
	const file = page.waitForEvent('download');
	await page.getByRole('button', { name: 'Export CSV' }).click();
	expect((await file).suggestedFilename()).toBe('flo-labels.csv');
	await page.route('**/api/v1/csv/*', (route) => route.abort());
	await page.getByRole('button', { name: 'Export CSV' }).click();
	await expect(page.getByText('flo does not answer.')).toBeVisible();
});

/** Chooses a file whose check gives this answer, and leaves the window open. */
async function plannedAs(page: Page, answer: Json, scene: string) {
	await alter(page, '**/api/v1/imports', (json) => ({ ...json, ...answer }), 'POST');
	await alter(page, /\/imports\/42\/apply$/, (json) => ({ ...json, state: 'applied' }), 'POST');
	await open(page, '/labels', { scene });
	await page.getByRole('button', { name: 'Import CSV' }).click();
	const dialog = page.getByRole('dialog', { name: 'Import labels' });
	await dialog
		.getByLabel('CSV file')
		.setInputFiles({ name: 'l.csv', mimeType: 'text/csv', buffer: Buffer.from('label\nx') });
	await dialog.getByRole('button', { name: 'Check the file' }).click();
	return dialog;
}

test('an import that only replaces edits says how many', async ({ page }) => {
	const none = { ...plan, added: 0, changed: 0, removed: 0, rows: [] };
	const dialog = await plannedAs(
		page,
		{ state: 'planned', needs_approval: '', plan: none },
		'role=operator'
	);
	await dialog.getByLabel('Replace the edits made in flo too').check();
	await dialog.getByRole('button', { name: 'Apply this import' }).click();
	await expect(page.getByText('is applied: 1 edit replaced.')).toBeVisible();
});

test('a list of mistakes at its limit says that there can be more', async ({ page }) => {
	const mistakes = Array.from({ length: 1000 }, (_, i) => ({ ...mistake, line: i + 2 }));
	const dialog = await plannedAs(
		page,
		{ state: 'refused', plan: { ...plan, rows: [], mistakes } },
		'role=operator'
	);
	await expect(dialog.getByRole('heading', { name: '1,000 mistakes or more' })).toBeVisible();
});

test('an operator hears that an admin has to import, and is not asked for a yes', async ({
	page
}) => {
	const needs_approval = 'It would remove 9 of 10 labels, and the limit is 20%.';
	const dialog = await plannedAs(page, { state: 'planned', needs_approval, plan }, 'role=operator');
	await expect(dialog).toContainText(`An admin has to import this file. ${needs_approval}`);
	await expect(dialog.getByRole('row').filter({ hasText: 'ops-lab' })).toContainText('14');
	await expect(dialog.getByLabel('I looked at this. Go on.')).toHaveCount(0);
	await expect(dialog.getByRole('button', { name: 'Apply this import' })).toHaveCount(0);
	await accessible(page);
	await dialog.getByRole('button', { name: 'Close' }).click();
	await expect(dialog).toHaveCount(0);
});
