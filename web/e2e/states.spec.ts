/** The five states of a page, and who may see it. */
import { expect, test } from '@playwright/test';
import { accessible, open } from './open.ts';

const panel = 'Traffic by application';

test('loading keeps the size, and says after two seconds what takes so long', async ({ page }) => {
	await open(page, '/parts', { scene: 'state=slow,only=query' });
	const chart = page.getByRole('region', { name: panel });
	await expect(chart).toHaveAttribute('aria-busy', 'true');
	const before = await chart.boundingBox();
	await expect(chart.getByText('Still reading the records of today and yesterday')).toBeVisible({
		timeout: 4000
	});
	await accessible(page);
	await expect(page.getByRole('slider', { name: `${panel}.` })).toBeVisible({ timeout: 8000 });
	const after = await chart.boundingBox();
	expect(Math.abs((after?.height ?? 0) - (before?.height ?? 0))).toBeLessThan(60);
});

test('empty says what to take away', async ({ page }) => {
	await open(page, '/parts?is=site:114', { scene: 'state=empty,only=query' });
	const chart = page.getByRole('region', { name: panel });
	await expect(chart).toContainText(
		/No traffic matches\. Remove Site S14 .*, or choose a longer period\./
	);
	await accessible(page);
});

test('partial shows the gap, names the router, and never draws a zero', async ({ page }) => {
	await open(page, '/parts', { scene: 'state=partial' });
	await expect(page.getByText(/s14-wan-r01 at S14 was silent from/)).toBeVisible();
	await expect(page.getByText('90.0% covered').first()).toBeVisible();
	const chart = page.getByRole('region', { name: panel });
	await expect(chart.locator('rect[data-gap="in"]')).toHaveCount(1);
	await expect(chart.locator('rect[data-gap="out"]')).toHaveCount(1);
	await expect(chart.getByText('No data from s14-wan-r01').first()).toBeVisible();
	// Two runs of points: before the gap and after it.
	const path = await chart.locator('path.band').first().getAttribute('d');
	expect(path?.match(/M/g)).toHaveLength(2);
	await expect(page.getByRole('region', { name: 'What changed' })).toContainText(
		'Not sure: this period is 90.0% covered.'
	);
	await accessible(page);
	// In the gap the readout has no number.
	const box = await chart.locator('rect[data-gap="in"]').boundingBox();
	await page.mouse.move((box?.x ?? 0) + (box?.width ?? 0) / 2, (box?.y ?? 0) + 40);
	await expect(chart.getByRole('group', { name: 'Values' })).toContainText('no data');
});

test('failed stays in its panel, and Try again asks once more', async ({ page, context }) => {
	await open(page, '/parts', { scene: 'state=failed,only=query' });
	const chart = page.getByRole('region', { name: panel });
	await expect(chart.getByRole('alert')).toContainText('The flow database does not answer.');
	await expect(page.getByRole('region', { name: 'Circuits' })).toContainText('s14-wan-r01');
	await accessible(page);
	await context.clearCookies();
	await chart.getByRole('button', { name: 'Try again' }).click();
	await expect(page.getByRole('slider', { name: `${panel}.` })).toBeVisible();
	await expect(page.getByRole('region', { name: 'What changed' }).getByRole('alert')).toBeVisible();
});

test('refused says who may see it', async ({ page }) => {
	await open(page, '/parts', { scene: 'state=refused,only=query' });
	const chart = page.getByRole('region', { name: panel });
	await expect(chart).toContainText('Only people who are signed in can see this.');
	await expect(chart.getByRole('button', { name: 'Try again' })).toHaveCount(0);
	await accessible(page);
});

test('flo that does not answer at all says so, and starts when it is back', async ({
	page,
	context
}) => {
	await open(page, '/parts', { scene: 'state=failed' });
	await expect(page.getByRole('alert')).toContainText('The flow database does not answer.');
	await context.clearCookies();
	await page.getByRole('button', { name: 'Try again' }).click();
	await expect(page.getByRole('slider', { name: `${panel}.` })).toBeVisible();
});

test('a page that is not there leads back', async ({ page }) => {
	await open(page, '/nowhere');
	await expect(page.getByRole('heading', { name: 'There is no such page' })).toBeVisible();
	await accessible(page);
});

test('a short link that does not answer can be tried again', async ({ page }) => {
	await page.route('**/api/v1/shares/*', (route) => route.abort());
	await open(page, '/s/k7m2p9');
	await expect(page.getByRole('alert')).toContainText('flo does not answer.');
	await page.unroute('**/api/v1/shares/*');
	await page.route('**/api/v1/shares/*', async (route) => {
		const response = await route.fetch();
		await route.fulfill({ response, json: { ...(await response.json()), page: '/parts' } });
	});
	await page.getByRole('button', { name: 'Try again' }).click();
	await expect(page).toHaveURL(/\/parts\?/);
});
