/** The one selection: search, pickers, period, a click in a chart, one step back, and the address of the page. */
import { expect, test, type Page } from '@playwright/test';
import { accessible, live, open } from './open.ts';

const chart = (page: Page) => page.getByRole('slider', { name: 'Traffic by application.' });
const part = (page: Page) => page.getByRole('region', { name: 'Traffic by application' });
const chip = (page: Page, name: RegExp) => page.getByRole('button', { name });
const selection = (page: Page): string => decodeURIComponent(new URL(page.url()).search);

test('typing a name suggests it, and Enter takes it', async ({ page }) => {
	await open(page, '/parts');
	await expect(chart(page)).toBeVisible();
	await page.keyboard.press('/');
	const box = page.getByRole('combobox', { name: 'Search' });
	await expect(box).toBeFocused();
	await box.pressSequentially('S1');
	const list = page.getByRole('listbox', { name: 'Suggestions' });
	await expect(list.getByRole('option').first()).toBeVisible();
	await accessible(page);
	await page.keyboard.press('ArrowDown');
	await expect(list.getByRole('option').first()).toHaveAttribute('aria-selected', 'true');
	await page.keyboard.press('Enter');
	await expect(chip(page, /Site S10 .*, remove/)).toBeVisible();
	await expect(box).toHaveValue('');
	await expect(box).toBeFocused();
	expect(selection(page)).toBe('?is=site:110');
	await page.keyboard.press('Backspace');
	await expect(chip(page, /Site S10/)).toHaveCount(0);
});

test('a word that means nothing is said, and stays', async ({ page }) => {
	await open(page, '/parts');
	const box = page.getByRole('combobox', { name: 'Search' });
	await box.fill('S01 nosuch');
	await box.press('Enter');
	await expect(page.getByRole('alert')).toContainText('flo does not know "nosuch".');
	await expect(box).toHaveValue('S01 nosuch');
	expect(selection(page)).toBe('');
	await accessible(page);
});

test('an address stays out of the address of the page', async ({ page, context }) => {
	await open(page, '/parts');
	const box = page.getByRole('combobox', { name: 'Search' });
	await box.fill('address:192.0.2.77');
	await box.press('Enter');
	await expect(chip(page, /192\.0\.2\.77 ?, remove/)).toBeVisible();
	await box.fill('router_app:ssl');
	await box.press('Enter');
	await expect(chip(page, /Named by router ssl ?, remove/)).toBeVisible();
	expect(page.url()).toMatch(/\?own=\w+$/);
	await page.reload();
	await expect(chip(page, /192\.0\.2\.77 ?, remove/)).toBeVisible();
	const other = await context.newPage();
	await open(other, page.url());
	await expect(other.getByRole('alert')).toContainText('A part of this selection is not here');
	await accessible(other);
	await other.getByRole('button', { name: 'Go on without it' }).click();
	await expect(other.getByRole('alert')).toHaveCount(0);
});

test('a click narrows, the clicked chart keeps its bands, and one step back undoes it', async ({
	page
}) => {
	await open(page, '/parts');
	const backup = page
		.getByRole('group', { name: 'Values' })
		.getByRole('button', { name: /^Backup/ });
	await expect(backup).toBeVisible();
	const top = (await chart(page).boundingBox())?.y;
	await backup.click();
	await expect(backup).toHaveAttribute('aria-pressed', 'true');
	await expect(backup).toBeFocused();
	await expect(chip(page, /Application Backup ?, remove/)).toBeVisible();
	await expect(part(page).locator('path.band:not(.off)')).toHaveCount(2);
	expect(await part(page).locator('path.band').count()).toBeGreaterThan(10);
	expect((await chart(page).boundingBox())?.y).toBe(top);
	expect(selection(page)).toMatch(/^\?is=app:\d+$/);
	const voice = page.getByRole('group', { name: 'Values' }).getByRole('button', { name: /^Voice/ });
	await voice.click({ modifiers: ['Shift'] });
	await expect(part(page).locator('path.band:not(.off)')).toHaveCount(4);
	await page.getByRole('button', { name: 'Back one step' }).click();
	await expect(part(page).locator('path.band:not(.off)')).toHaveCount(2);
	await page.goBack();
	await expect(chip(page, /Application/)).toHaveCount(0);
	expect(selection(page)).toBe('');
});

test('a click on a band narrows to it', async ({ page }) => {
	await open(page, '/parts');
	const name = part(page).locator('text.name', { hasText: 'Voice and video' }).first();
	await expect(name).toBeVisible();
	const box = await name.boundingBox();
	await page.mouse.click((box?.x ?? 0) + 20, (box?.y ?? 0) + (box?.height ?? 0) / 2);
	await expect(chip(page, /Application Voice and video ?, remove/)).toBeVisible();
	await page.getByRole('button', { name: 'Clear all' }).click();
	await expect(chip(page, /Application/)).toHaveCount(0);
});

test('a picker finds and chooses by keyboard, and several values widen', async ({ page }) => {
	await open(page, '/parts');
	await expect(chart(page)).toBeVisible();
	await page
		.getByRole('region', { name: 'Selection' })
		.getByRole('button', { name: 'Site', exact: true })
		.click();
	const find = page.getByRole('combobox', { name: 'Find: Site' });
	await expect(find).toBeFocused();
	await expect(page.getByRole('option').first()).toBeVisible();
	await accessible(page);
	await page.keyboard.press('Enter');
	await page.keyboard.press('ArrowDown');
	await page.keyboard.press('Enter');
	await expect(page.getByRole('option', { selected: true })).toHaveCount(2);
	await page.keyboard.press('Escape');
	await expect(
		page
			.getByRole('region', { name: 'Selection' })
			.getByRole('button', { name: 'Site', exact: true })
	).toBeFocused();
	await expect(chip(page, /Site .* or .*, remove/)).toBeVisible();
	expect(selection(page)).toMatch(/^\?is=site:\d+,\d+$/);
});

test('direction, starter and period stand in the address, and Total adds up', async ({ page }) => {
	await open(page, '/parts');
	const values = page.getByRole('group', { name: 'Values' });
	await expect(values).toContainText('↓ Out');
	await page.getByRole('button', { name: 'Total', exact: true }).click();
	await expect(values).toContainText('In and out');
	await expect(values).not.toContainText('↓ Out');
	await page.getByRole('button', { name: 'Inbound', exact: true }).click();
	await expect(values).not.toContainText('no data');
	await expect(page.getByRole('region', { name: 'Busiest sites' })).not.toContainText('only');
	await page.getByRole('button', { name: 'Total', exact: true }).click();
	await page.getByRole('button', { name: 'Started by anyone' }).click();
	await page.getByRole('button', { name: 'Started here' }).click();
	await page.getByRole('button', { name: 'Today and yesterday' }).click();
	await page.getByRole('button', { name: 'Last 6 hours' }).click();
	expect(selection(page)).toBe('?is=initiator:near&dir=total&t=6h');
	await page.getByRole('button', { name: 'Last 6 hours' }).click();
	await page.getByLabel('From', { exact: true }).fill('2026-12-26T08:00');
	await page.getByLabel('To', { exact: true }).fill('2026-12-26T07:00');
	await page.getByRole('button', { name: 'Show this period' }).click();
	await expect(page.getByRole('alert')).toHaveText('The end is before the start.');
	await page.getByLabel('To', { exact: true }).fill('2026-12-26T09:30');
	await page.getByRole('button', { name: 'Show this period' }).click();
	await expect(page.getByText('Dec 26, 08:00 to 09:30 EST')).toBeVisible();
	expect(selection(page)).toContain('t=20261226T1300/20261226T1430');
});

test('the period zooms and moves with buttons, by dragging and with keys', async ({ page }) => {
	await open(page, '/parts?t=6h');
	await expect(chart(page)).toBeVisible();
	const later = page.getByRole('button', { name: 'Later' });
	await expect(later).toBeDisabled();
	await page.getByRole('button', { name: 'Zoom in', exact: true }).click();
	await expect(page).toHaveURL(/&z=/);
	await expect(later).toBeEnabled();
	await page.getByRole('button', { name: 'Zoom out', exact: true }).click();
	await expect(page).not.toHaveURL(/z=/);

	const box = await chart(page).boundingBox();
	const y = (box?.y ?? 0) + 200;
	await page.mouse.move((box?.x ?? 0) + 300, y);
	await page.mouse.down();
	await page.mouse.move((box?.x ?? 0) + 600, y, { steps: 5 });
	await page.mouse.up();
	await expect(page).toHaveURL(/&z=/);
	await page.getByRole('button', { name: 'Back one step' }).click();
	await expect(page).not.toHaveURL(/z=/);

	const start = page.getByRole('slider', { name: 'Start' });
	await start.focus();
	await page.keyboard.press('PageUp');
	await page.keyboard.press('PageUp');
	await expect(page).toHaveURL(/&z=/);
	await expect(start).toBeFocused();
	const slider = await start.boundingBox();
	await page.mouse.move((slider?.x ?? 0) + 4, (slider?.y ?? 0) + 10);
	await page.mouse.down();
	await page.mouse.move((slider?.x ?? 0) + 204, (slider?.y ?? 0) + 10, { steps: 4 });
	const before = page.url();
	await page.mouse.up();
	await expect(page).not.toHaveURL(before);
});

test('a short link keeps the view, and no address is in it', async ({ page }) => {
	let stored: unknown;
	await page.route('**/api/v1/shares', async (route) => {
		stored = route.request().postDataJSON();
		await route.continue();
	});
	await open(page, '/parts?is=site:114&dir=total&split=1');
	await expect(chart(page)).toBeVisible();
	await page.getByRole('button', { name: 'Share' }).click();
	const link = page.getByRole('textbox', { name: 'Link' });
	await expect(link).toHaveValue(/\/s\/\w+$/);
	await accessible(page);
	expect(stored).toMatchObject({
		page: '/parts',
		exact: true,
		focus: { selection: [{ field: 'site', values: ['114'] }], direction: 'both' },
		options: { split: '1', total: true }
	});
	await page.getByRole('button', { name: 'Follow the clock' }).click();
	await expect
		.poll(() => stored)
		.toMatchObject({ exact: false, focus: { time: { preset: 'today-and-yesterday' } } });

	await page.route('**/api/v1/shares/*', async (route) => {
		const response = await route.fetch();
		await route.fulfill({
			response,
			json: {
				...(await response.json()),
				...(stored as object),
				changed: [{ kind: 'group', id: '101', name: 'Internet business' }]
			}
		});
	});
	await page.goto('/s/k7m2p9');
	await expect(page).toHaveURL(/\/parts\?/);
	expect(selection(page)).toBe('?is=site:114&dir=total&split=1');
	await expect(page.getByText('Internet business changed since this link was made.')).toBeVisible();
});

test('new data brings a new point, and only then the page asks again', async ({ page }) => {
	let asked = 0;
	page.on('request', (r) => void (asked += Number(r.url().endsWith('/api/v1/query'))));
	const send = await live(page);
	await open(page, '/parts?t=1h');
	await expect(chart(page)).toBeVisible();
	await expect(page.locator('[aria-busy="true"]')).toHaveCount(0);
	const first = asked;
	// The same minute again: only the status is asked.
	const status = page.waitForResponse('**/api/v1/status');
	await send('newest', { newest: '2026-12-26T15:00:20Z' });
	await status;
	expect(asked).toBe(first);
	await send('newest', { newest: '2026-12-26T15:01:20Z' });
	await expect.poll(() => asked).toBeGreaterThan(first);
	await expect(chart(page)).toBeVisible();
});

test('a part of a period that has moved on still shows, and can be brought back', async ({
	page
}) => {
	await open(page, '/parts?t=1h&z=20261225T1000/20261225T1100');
	await expect(page.getByText('Dec 25, 05:00 to 06:00 EST')).toBeVisible();
	const start = await page.getByRole('slider', { name: 'Start' }).boundingBox();
	expect(start?.x).toBeGreaterThan(0);
	await page.getByRole('button', { name: 'Clear all' }).click();
	await expect(page).toHaveURL(/\?t=1h$/);
});

test('suggestions that change under the arrow keys never cost a word', async ({ page }) => {
	const item = (text: string) => ({
		text,
		start: 0,
		end: 0,
		ref: { kind: 'site', id: '1', name: text }
	});
	let go = (): void => undefined;
	const held = new Promise<void>((done) => (go = done));
	await page.route('**/api/v1/search/suggest', async (route) => {
		const { text } = route.request().postDataJSON() as { text: string };
		const late = text.endsWith('S1');
		if (late) await held;
		await route.fulfill({
			json: { items: late ? [item('S1x')] : ['S01', 'S02', 'S03'].map(item) }
		});
	});
	await open(page, '/parts');
	const box = page.getByRole('combobox', { name: 'Search' });
	await box.pressSequentially('router:301 S');
	await expect(page.getByRole('option')).toHaveCount(3);
	await box.pressSequentially('1');
	for (let i = 0; i < 3; i++) await page.keyboard.press('ArrowDown');
	await expect(page.getByRole('option', { selected: true })).toHaveText(/S03/);
	go();
	await expect(page.getByRole('option')).toHaveCount(1);
	const parsed = page.waitForRequest('**/api/v1/search/parse');
	await page.keyboard.press('Enter');
	expect((await parsed).postDataJSON()).toEqual({ text: 'router:301 S1' });
});

test('a short choice has room for enough points, and Zoom in never makes it longer', async ({
	page
}) => {
	await open(page, '/parts?t=1h');
	await chart(page).focus();
	for (let i = 0; i < 3; i++) await page.keyboard.press('Shift+ArrowLeft');
	await page.keyboard.press('Enter');
	await expect(page).toHaveURL(/z=20261226T1448(\/|%2F)20261226T1458/);
	await expect(page.getByRole('button', { name: 'Zoom in', exact: true })).toBeDisabled();
});
