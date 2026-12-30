/** Published settings: how far Go back works, and where it ends. */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { accessible, changes, open } from './open.ts';

type Schema = components['schemas'];

const versions = (page: Page, whole: number, all: number) =>
	changes<Schema['SettingsVersionList']>(page, '/settings-versions?*', (list) => {
		const [one] = list.items;
		if (one)
			list.items = Array.from({ length: all }, (_, i) => ({
				...one,
				version: all - i,
				can_restore: i < whole,
				loaded: i === 0
			}));
		list.total = all;
	});

test('the list of versions says how far Go back works, and where it ends', async ({ page }) => {
	await versions(page, 50, 53);
	await open(page, '/admin/settings');
	const list = page.getByRole('region', { name: 'Published settings' }).last();
	await expect(page.getByText('"Go back" works for the newest 50.')).toBeVisible();
	const end = list.getByRole('row').filter({ hasText: '"Go back" ends here.' });
	await expect(end).toHaveCount(1);
	// Version 53 is in use, 4 is the last of the 50, and the mark stands between 4 and 3.
	await expect(list.getByRole('button', { name: /^Go back/ })).toHaveCount(49);
	const text = await list.getByRole('row').allInnerTexts();
	const mark = text.findIndex((t) => t.includes('ends here'));
	expect(text[mark - 1]).toMatch(/^4\s/);
	expect(text[mark - 1]).toContain('Go back');
	expect(text[mark + 1]).toMatch(/^3\s/);
	expect(text.slice(mark + 1).join()).not.toContain('Go back');
	await accessible(page);
});

test('no end is marked while every version can come back', async ({ page }) => {
	await versions(page, 50, 12);
	await open(page, '/admin/settings');
	await expect(page.getByRole('button', { name: /^Go back/ })).toHaveCount(11);
	await expect(page.getByText('ends here')).toHaveCount(0);
});
