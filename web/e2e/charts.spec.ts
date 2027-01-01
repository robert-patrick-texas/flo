/** Each chart by keyboard, and the numbers, the file, the picture and the explanation behind it. */
import { expect, test, type Page } from '@playwright/test';
import { readFileSync } from 'node:fs';
import { accessible, answers, block, open } from './open.ts';

const menu = async (page: Page, title: string, item: string): Promise<void> => {
	await block(page, title)
		.getByRole('button', { name: `Menu: ${title}` })
		.click();
	await page.getByRole('button', { name: item }).click();
};

test('the time chart by keyboard: one moment, a part, and the way back', async ({ page }) => {
	await open(page, '/parts?t=6h');
	const chart = page.getByRole('slider', { name: 'Traffic by application.' });
	const values = page.getByRole('group', { name: 'Values' });
	await expect(values).toContainText('Average');
	await chart.focus();
	await page.keyboard.press('PageDown');
	await expect(values).toContainText('Sat, Dec 26,');
	await expect(chart).toHaveAttribute(
		'aria-valuetext',
		/^Sat, Dec 26, \d\d:\d\d: [\d.]+ \wbps in, [\d.]+ \wbps out$/
	);
	await page.keyboard.press('Shift+PageDown');
	await expect(chart).toHaveAttribute('aria-valuetext', /chosen\. Enter shows it\.$/);
	await page.keyboard.press('Enter');
	await expect(page).toHaveURL(/&z=/);
	await expect(chart).toBeFocused();
	await page.keyboard.press('Home');
	await page.keyboard.press('Escape');
	await expect(values).toContainText('Average');
});

test('the map by keyboard: from site to site, zoom, and Enter narrows', async ({ page }) => {
	await open(page, '/parts');
	const map = page.getByRole('group', { name: /^Map of sites/ });
	const first = map.getByRole('button', { name: /^S01 / });
	await expect(first).toHaveAttribute('tabindex', '0');
	await expect(map.locator('[tabindex="0"]')).toHaveCount(1);
	await first.focus();
	await page.keyboard.press('ArrowRight');
	await expect(first).not.toBeFocused();
	await page.keyboard.press('ArrowLeft');
	await expect(first).toBeFocused();
	const whole = await map.getAttribute('viewBox');
	await page.keyboard.press('+');
	await expect(map).not.toHaveAttribute('viewBox', whole ?? '');
	await expect(first).toBeFocused();
	await page.keyboard.press('Enter');
	await expect(first).toHaveAttribute('aria-pressed', 'true');
	await expect(page.getByRole('button', { name: /Site.* S01 .*, remove/ })).toBeVisible();
	await expect(first).toBeFocused();
});

test('the Sankey by keyboard: a name, its streams, and Enter narrows', async ({ page }) => {
	await open(page, '/parts');
	const sankey = page.getByRole('group', { name: 'Who talks to what' });
	const voice = sankey.getByRole('button', { name: /^Voice and video/ });
	await expect(sankey.getByRole('button', { name: /^West/ })).toBeVisible(); // on a slow machine the two columns of a phone come first
	await voice.focus();
	await page.keyboard.press('ArrowRight');
	await expect(block(page, 'Who talks to what').getByRole('status')).toHaveText(
		/ to .*: .*bps\. Enter narrows to it\.$/
	);
	await expect(sankey.locator('path.link.on')).toHaveCount(1);
	await page.keyboard.press('Escape');
	await expect(sankey.locator('path.link.on')).toHaveCount(0);
	await page.keyboard.press('Enter');
	await expect(voice).toHaveAttribute('aria-pressed', 'true');
});

test('two charts have a scale each', async ({ page }) => {
	await open(page, '/parts');
	const chart = block(page, 'Traffic by application');
	await expect(chart.locator('.zero')).toHaveCount(2);
	const same = await chart
		.locator('.zero')
		.evaluateAll((l) => new Set(l.map((e) => e.getAttribute('y1'))).size);
	expect(same).toBe(1);
	await chart.getByRole('button', { name: 'Two charts' }).click();
	await expect(page).toHaveURL(/split=1/);
	await expect
		.poll(() =>
			chart.locator('.zero').evaluateAll((l) => new Set(l.map((e) => e.getAttribute('y1'))).size)
		)
		.toBe(2);
	await accessible(page);
});

test('every chart has its numbers as a table and as a file', async ({ page }) => {
	await open(page, '/parts');
	const sites = block(page, 'Busiest sites');
	await sites.getByRole('button', { name: 'Fewer rows: Busiest sites' }).click();
	await expect(sites.locator('ol > li')).toHaveCount(10);
	await sites.getByRole('button', { name: 'Table: Busiest sites' }).click();
	const table = sites.getByRole('table');
	await expect(table.getByRole('row')).toHaveCount(12);
	await expect(table.getByRole('link', { name: 'S01' })).toHaveAttribute('href', '/sites/101');
	await table.getByRole('button', { name: 'Both' }).click();
	await expect(table.getByRole('columnheader', { name: 'Both' })).toHaveAttribute(
		'aria-sort',
		'descending'
	);
	await accessible(page);
	const file = page.waitForEvent('download');
	await menu(page, 'Busiest sites', 'Save these numbers as CSV');
	const download = await file;
	expect(download.suggestedFilename()).toBe('flo-busiest-sites.csv');
	const text = readFileSync(await download.path(), 'utf8');
	expect(text.split('\r\n')[0]).toContain('Site,Detail,"In, bits per second"');
	expect(text.split('\r\n')[1]).toMatch(/^S01,Alabama,\d+,\d+,\d+$/);
});

test('all rows come as a file of the server', async ({ page }) => {
	await open(page, '/parts');
	await expect(block(page, 'Busiest sites').locator('ol')).toBeVisible();
	await menu(page, 'Busiest sites', 'Save all rows as CSV');
	const button = page.getByRole('button', { name: 'Download' });
	await expect(button).toBeVisible();
	await accessible(page);
	const file = page.waitForEvent('download');
	const asked = page.waitForRequest(/\/api\/v1\/exports\/\d+\/file$/);
	await button.click();
	expect((await asked).method()).toBe('GET');
	expect((await file).suggestedFilename()).toMatch(/\.csv$/);
});

for (const title of ['Traffic by application', 'Networks by application'])
	test(`a picture of ${title}`, async ({ page }) => {
		// Without TLS a page has no clipboard: the picture is saved.
		await page.addInitScript(() =>
			Object.defineProperty(navigator, 'clipboard', { value: undefined })
		);
		await open(page, '/parts', { theme: 'dark' });
		await expect(block(page, title).locator('svg, table').first()).toBeVisible();
		const file = page.waitForEvent('download');
		await menu(page, title, 'Copy as picture');
		const png = readFileSync(await (await file).path());
		const size = await block(page, title).boundingBox();
		expect(png.readUInt32BE(16)).toBeCloseTo(2 * (Math.ceil(size?.width ?? 0) + 32), -1);
		// The panel, its edge, and the line that says what it shows.
		expect(png.readUInt32BE(20)).toBeCloseTo(2 * (Math.ceil(size?.height ?? 0) + 46), -1);
		// More than one color: something is drawn on it.
		const colors = await page.evaluate(
			async (data) => {
				const image = new Image();
				image.src = data;
				await image.decode();
				const canvas = document.createElement('canvas');
				[canvas.width, canvas.height] = [image.width, image.height];
				const paint = canvas.getContext('2d');
				paint?.drawImage(image, 0, 0);
				const all =
					paint?.getImageData(0, 0, image.width, image.height).data ?? new Uint8ClampedArray();
				const seen = new Set<string>();
				for (let i = 0; i < all.length; i += 400) seen.add(`${all[i]},${all[i + 1]},${all[i + 2]}`);
				return seen.size;
			},
			'data:image/png;base64,' + png.toString('base64')
		);
		expect(colors).toBeGreaterThan(20);
	});

test('the numbers explain themselves', async ({ page }) => {
	await open(page, '/parts?is=site:114', { scene: 'state=partial' });
	await expect(page.getByRole('slider', { name: 'Traffic by application.' })).toBeVisible();
	await menu(page, 'Traffic by application', 'Explain these numbers');
	const dialog = page.getByRole('dialog', { name: 'Traffic by application: these numbers' });
	await expect(dialog).toContainText('Each flow once');
	await expect(dialog).toContainText('Site S14');
	await expect(dialog).toContainText('s14-wan-r01 at S14 was silent');
	await accessible(page);
	await page.keyboard.press('Escape');
	await expect(dialog).toHaveCount(0);
});

test('a form says each mistake in its place', async ({ page }) => {
	await open(page, '/parts');
	await page.getByRole('button', { name: 'Add a site' }).click();
	const dialog = page.getByRole('dialog', { name: 'Add a site' });
	await expect(dialog.getByLabel('Code')).toHaveAccessibleDescription(
		/S01 is used by another site\./
	);
	await accessible(page);
	await page.keyboard.press('Escape');
	await expect(page.getByRole('button', { name: 'Add a site' })).toBeFocused();
});

test('a router in the selection turns the charts to what the router saw', async ({ page }) => {
	const views = new Set<string>();
	await page.route('**/api/v1/query', async (route) => {
		views.add((route.request().postDataJSON() as { view: string }).view);
		await route.continue();
	});
	await open(page, '/parts?is=router:301');
	await expect(page.getByRole('slider', { name: 'Traffic by application.' })).toBeVisible();
	expect([...views]).toEqual(['interface']);
});

test('days after a change of the clocks stand at their own midnight', async ({ page }) => {
	const starts = ['10-30T04', '10-31T04', '11-01T04', '11-02T05', '11-03T05'].map(
		(t) => `2026-${t}:00:00Z`
	);
	await answers(page, (a, q) => {
		if (q.kind !== 'series') return;
		for (const row of [a.total, a.rest.row, ...a.rows]) {
			row.points_in = row.points_in?.slice(0, 5) ?? [];
			row.points_out = row.points_out?.slice(0, 5) ?? [];
		}
		a.info.step = 86_400;
		Object.assign(a, { points: 5, start: starts[0], starts, covered: [1, 1, 1, 1, 1] });
	});
	await open(page, '/parts?t=20261030T0400/20261104T0500');
	const chart = page.getByRole('slider', { name: 'Traffic by application.' });
	await chart.focus();
	await page.keyboard.press('ArrowLeft');
	const panels = block(page, 'Traffic by application');
	await expect(panels.getByRole('group', { name: 'Values' })).toContainText('Mon, Nov 2, 00:00');
	const tick = await panels.locator('text.tick', { hasText: 'Nov 2' }).getAttribute('x');
	expect(Number(tick)).toBeCloseTo(
		Number(await panels.locator('line.cursor').getAttribute('x1')),
		1
	);
	const start = page.getByRole('slider', { name: 'Start', exact: true });
	await start.focus();
	for (let i = 0; i < 3; i++) await page.keyboard.press('ArrowRight');
	await expect(start).toHaveAttribute('aria-valuetext', 'Mon, Nov 2, 00:00');
	await expect(page).toHaveURL(/z=20261102T0500(\/|%2F)20261104T0500/);
});
