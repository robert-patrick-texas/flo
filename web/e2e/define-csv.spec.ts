/** CSV files of labels and organizations: the plan first, then the change. */
import { expect, test } from '@playwright/test';
import { accessible, open } from './open.ts';

type Json = Record<string, unknown>;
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
	await expect(dialog).toContainText('adds 12, changes 3 and removes 0. 1,840 stay as they are.');
	await expect(dialog).toContainText('Only the first 1 of 15 changes are here.');
	await accessible(page);
	const go = dialog.getByRole('button', { name: 'Import', exact: true });
	await expect(go).toBeDisabled();
	expect(applied).toEqual([]);
	await dialog.getByLabel('Yes, do it').check();
	await dialog.getByLabel('Take the values of the file').check();
	await go.click();
	await expect(page.getByText(/is imported: 15 changes/)).toBeVisible();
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
	await expect(dialog.getByRole('alert')).toContainText('Nothing was imported.');
	await expect(dialog.getByRole('row').filter({ hasText: '14' })).toContainText('Did you mean');
	await expect(dialog.getByRole('button', { name: 'Import', exact: true })).toHaveCount(0);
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
