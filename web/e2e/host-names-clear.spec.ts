/** Host names: the clearing of looked-up names. */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { sent } from './admin.ts';
import { accessible, changes, open, problem } from './open.ts';

type Schema = components['schemas'];
const dialog = (page: Page) => page.getByRole('dialog');

test('Clear says first how many names go, and asks again for another range', async ({ page }) => {
	const bodies = sent(page, 'POST', '/host-names/clear');
	await changes<Schema['HostNamesCleared']>(page, '/host-names/clear?*', (a, asked) => {
		const { range } = asked.postDataJSON() as Schema['HostNameClearing'];
		a.names = range === '192.0.2.0/24' ? 1 : range ? 0 : 1214;
	});
	await open(page, '/host-names');
	await page.getByRole('button', { name: 'Clear looked-up names' }).click();
	const form = dialog(page);
	const check = form.getByRole('button', { name: 'Check' });
	const range = form.getByLabel('Only in this range');
	await check.click();
	await expect(form).toContainText('1,214 looked-up names go. Given names stay.');
	// The second click of a double click finds "Clear" in the place of "Check", and does nothing.
	await form.getByRole('button', { name: 'Clear 1,214' }).dispatchEvent('click', { detail: 2 });
	await expect(form.getByRole('button', { name: 'Clear 1,214' })).toBeEnabled();
	await accessible(page);
	await range.fill('198.51.100.0/24');
	await expect(form).not.toContainText('1,214');
	await check.click();
	// flo names clear does so too: the answers "no name" go, and flo asks again.
	await expect(form).toContainText(
		'No looked-up name is there. While lookups are on, you can clear'
	);
	await expect(form.getByRole('button', { name: 'Clear', exact: true })).toBeEnabled();
	await range.fill('192.0.2.0/24');
	// Enter twice: the focus is no longer in the field.
	await range.press('Enter');
	await expect(form).toContainText('1 looked-up name goes.');
	await page.keyboard.press('Enter');
	await expect(form).toBeVisible();
	expect(bodies.every((b) => b.dry)).toBe(true);
	await form.getByRole('button', { name: 'Clear 1', exact: true }).click();
	await expect(page.getByText('1 looked-up name is cleared.')).toBeVisible();
	await expect(form).toHaveCount(0);
	expect(bodies.at(-1)).toEqual({ body: { range: '192.0.2.0/24' }, dry: false });
	expect(bodies[0]?.body).toEqual({});
});

test('a range that is none clears nothing', async ({ page }) => {
	await page.route('**/api/v1/host-names/clear?*', (route) =>
		problem(route, 400, { fields: [{ field: 'range', message: 'is no range' }] })
	);
	await open(page, '/host-names');
	await page.getByRole('button', { name: 'Clear looked-up names' }).click();
	const range = dialog(page).getByLabel('Only in this range');
	await range.fill('here');
	await dialog(page).getByRole('button', { name: 'Check' }).click();
	await expect(range).toHaveAccessibleDescription(/is no range/);
	await expect(dialog(page).getByRole('button', { name: 'Check' })).toBeEnabled();
});
