/** Data quality: what counted twice or nowhere in the sample, and what an admin confirms to mend it. */
import { expect, test } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { sent } from './admin.ts';
import { accessible, changes, open, panel, says } from './open.ts';

type Schema = components['schemas'];

test('an admin lets an interface count only some sites, and counts the past again', async ({
	page
}) => {
	const all = sent(page, 'POST', '/interfaces/roles');
	await open(page, '/quality');
	const box = panel(page, 'Counted once');
	await expect(box).toContainText('flo looked at 18,250 conversations, one in 64, of');
	const row = box.getByRole('row', { name: /Twice/ });
	await expect(row).toContainText('38%');
	await expect(row).toContainText('It crosses the server network from DC1.');
	await row.getByRole('button', { name: /^Mend/ }).click();
	const form = page.getByRole('dialog');
	const sites = form.getByRole('group', { name: 'Traffic enters here only from' });
	await expect(sites.getByRole('button', { name: /remove$/ })).toHaveText([/DC1/, /DC2/, /DC3/]);
	await form.getByRole('button', { name: 'Check' }).click();
	await expect(form.getByRole('button', { name: 'Save' })).toBeVisible();
	await sites.getByRole('button', { name: /DC3/ }).click(); // a change asks again
	await expect(form.getByRole('button', { name: 'Check' })).toBeVisible();
	await form.getByLabel('Count stored flows again too').check();
	await form.getByLabel('From', { exact: true }).fill('2026-12-24T00:00');
	await accessible(page);
	await form.getByRole('button', { name: 'Check' }).click();
	await form.getByRole('button', { name: 'Save' }).click();
	await expect(page.getByText(/is saved\. The next look says/)).toBeVisible();
	expect(all.map((r) => r.dry)).toEqual([true, true, false]);
	expect(all[2]?.body).toEqual({
		interfaces: [704],
		only_sites: [201, 202],
		rebuild_from: '2026-12-24T05:00:00.000Z'
	});
});

test('a pool gets one more gateway, and keeps all that it had', async ({ page }) => {
	const all = sent(page, 'PUT', '/sites/160');
	await open(page, '/quality');
	const row = panel(page, 'Counted once').getByRole('row', { name: /Nowhere/ });
	await row.getByRole('button', { name: /^Mend/ }).click();
	const form = page.getByRole('dialog');
	await expect(
		form.getByRole('group', { name: 'At the firewall of' }).getByRole('button', { name: /remove$/ })
	).toHaveText([/DC1/, /DC2/, /DC4/]);
	await form.getByRole('button', { name: 'Check' }).click();
	await form.getByRole('button', { name: 'Save' }).click();
	await expect(page.getByText(/S60 is saved/)).toBeVisible();
	expect(all[1]?.body).toMatchObject({ code: 'S60', behind_ids: [201, 202, 204] });
});

test('a gateway that somebody added since the look stays', async ({ page }) => {
	await changes<Schema['Site']>(page, '/sites/160', (site) => {
		site.behind_ids = [201, 203];
	});
	const all = sent(page, 'PUT', '/sites/160');
	await open(page, '/quality');
	const row = panel(page, 'Counted once').getByRole('row', { name: /Nowhere/ });
	await row.getByRole('button', { name: /^Mend/ }).click();
	const form = page.getByRole('dialog');
	await form.getByRole('button', { name: 'Check' }).click();
	await expect(form.getByRole('button', { name: 'Save' })).toBeVisible();
	expect(all[0]?.body).toMatchObject({ behind_ids: [201, 203, 202, 204] });
});

test('others see it and change nothing, and before the first look flo says so', async ({
	page
}) => {
	await open(page, '/quality', { scene: 'role=read-only' });
	const box = panel(page, 'Counted once');
	await expect(box.getByRole('row', { name: /Twice/ })).toBeVisible();
	await expect(box.getByRole('button', { name: /^Mend/ })).toHaveCount(0);
	await says(page, '/quality/counted-once', {
		from: null,
		to: null,
		one_in: 64,
		conversations: 0,
		items: [],
		total: 0
	});
	await open(page, '/quality');
	await expect(box).toContainText('flo has not looked yet.');
	await changes<Schema['CountedOnce']>(page, '/quality/counted-once', (look) => {
		Object.assign(look, { items: [], total: 0 });
	});
	await open(page, '/quality');
	await expect(box).toContainText(
		'No mistake among the conversations that began and ended in this hour.'
	);
});

test('on a phone the panel and its form fit', async ({ page }) => {
	await page.setViewportSize({ width: 390, height: 844 });
	await open(page, '/quality');
	const box = panel(page, 'Counted once');
	await box.getByRole('button', { name: /^Mend/ }).first().click();
	const wide = await page.evaluate(() => document.documentElement.scrollWidth);
	expect(wide).toBeLessThanOrEqual(390);
	await accessible(page);
});
