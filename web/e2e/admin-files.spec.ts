/** The file of a past import, the audit as a file, and how long both stay. */
import { readFileSync } from 'node:fs';
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { says } from './admin.ts';
import { accessible, noSidewaysScroll, open } from './open.ts';

type Import = components['schemas']['Import'];
const made: Import = {
	id: 12,
	kind: 'ranges',
	name: 'ranges.csv',
	state: 'applied',
	at: '2026-12-26T14:00:00Z',
	by: 'Example Admin',
	source: { kind: 'source', id: '100', name: 'CSV' }
};
const content = async (page: Page, button: string): Promise<[name: string, text: string]> => {
	const [file] = await Promise.all([
		page.waitForEvent('download'),
		page.getByRole('button', { name: button }).click()
	]);
	return [file.suggestedFilename(), readFileSync(await file.path(), 'utf8')];
};

test('the file of a past import comes back under its name, while flo has it', async ({ page }) => {
	await says(page, '/imports/12', { ...made, has_file: true });
	await open(page, '/flo/admin/imports/12');
	const [name, text] = await content(page, 'Save the file');
	expect(name).toBe('ranges.csv');
	expect(text).toContain('prefix,site');
	await says(page, '/imports/12', made);
	await page.reload();
	await expect(page.getByText('The file and the plan of this import are gone')).toBeVisible();
	await expect(page.getByRole('button', { name: 'Save the file' })).toHaveCount(0);
});

test('a file that went in the meantime is said in words', async ({ page }) => {
	await says(page, '/imports/12', { ...made, has_file: true });
	await page.route('**/api/v1/imports/12/file', (route) =>
		route.fulfill({
			status: 404,
			contentType: 'application/problem+json',
			json: {
				code: 'file_gone',
				status: 404,
				title: 'flo does not have the file any more.',
				next: 'x'
			}
		})
	);
	await open(page, '/admin/imports/12');
	await page.getByRole('button', { name: 'Save the file' }).click();
	await expect(page.getByText('flo does not have the file any more.').first()).toBeVisible();
});

test('the file of the audit asks with the filters of the page', async ({ page }) => {
	await open(page, '/admin/audit?action=changed&kind=label');
	const listed = page.waitForRequest((r) => /\/audit\?.*find=contra.*from=/.test(r.url()));
	await page.getByLabel('Find a name').fill('contra');
	await page.getByLabel('From', { exact: true }).fill('2026-12-01T00:00');
	await expect(page.getByText('An entry stays for 365 days.')).toBeVisible();
	const asked = page.waitForRequest(/\/api\/v1\/audit\/file/);
	const from = new URL((await listed).url()).searchParams.get('from'); // the list waits until nobody types
	const [name] = await content(page, 'Save as CSV');
	expect(name).toBe('flo-audit.csv');
	const q = new URL((await asked).url()).searchParams;
	expect([q.get('action'), q.get('kind'), q.get('find')]).toEqual(['changed', 'label', 'contra']);
	expect(q.get('from')).toBe(from);
	expect([q.has('limit'), q.has('to')]).toEqual([false, false]);
});

test('a page names no time that the server did not say', async ({ page }) => {
	await open(page, '/admin/imports', { scene: 'state=failed,only=listOptions' });
	await expect(page.getByText('as long as the audit keeps its entries')).toBeVisible();
	await open(page, '/admin/audit', { scene: 'state=failed,only=listOptions' });
	await expect(page.getByText('Each change, sign-in and export')).toBeVisible();
	await expect(page.getByText('An entry stays')).toHaveCount(0);
});

for (const width of [390, 1440, 1920])
	test(`the pages at ${width}`, async ({ page }) => {
		await says(page, '/imports/12', { ...made, has_file: true });
		for (const [path, words] of [
			['/admin/imports', 'An import stays in this list for 365 days.'],
			['/admin/audit', 'An entry stays for 365 days.'],
			['/admin/imports/12', 'Save the file']
		] as const) {
			await open(page, path, { width });
			await expect(page.getByText(words).first()).toBeVisible();
			await noSidewaysScroll(page);
			await accessible(page);
			await page.screenshot({
				path: `test-results/files${path.replaceAll('/', '-')}-${width}.png`,
				fullPage: true
			});
		}
	});
