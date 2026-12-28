/** Making and changing the panels of a dashboard, by mouse and by keyboard. */
import { expect, test } from '@playwright/test';
import { order, remember } from './boards.ts';
import { accessible, noSidewaysScroll, open, panel } from './open.ts';

test('panels move, grow and go by keyboard, and the focus stays', async ({ page }) => {
	const store = await remember(page);
	await open(page, '/dashboards/200/edit');
	const handle = page.getByRole('button', { name: /^Move First, place/ });
	await handle.focus();
	await page.keyboard.press('ArrowRight');
	expect(await order(page)).toEqual(['p2', 'p1', 'p3']);
	await expect(handle).toBeFocused();
	await expect(handle).toHaveAccessibleName(/place 2 of 3/);
	await page.keyboard.press('ArrowDown');
	await page.keyboard.press('ArrowDown');
	expect(await order(page)).toEqual(['p2', 'p3', 'p1']);
	const corner = page.getByRole('button', { name: /^Size of First/ });
	await corner.focus();
	await page.keyboard.press('ArrowLeft');
	await page.keyboard.press('ArrowDown');
	await expect(corner).toHaveAccessibleName(/5 of 12 columns, 3 steps high/);
	await page.getByRole('button', { name: 'Remove Second' }).press('Enter');
	expect(await order(page)).toEqual(['p3', 'p1']);
	await page.getByRole('button', { name: 'Undo' }).press('Enter');
	expect(await order(page)).toEqual(['p2', 'p3', 'p1']);
	await accessible(page);
	await page.getByRole('button', { name: 'Save', exact: true }).press('Enter');
	await expect(page).toHaveURL(/\/dashboards\/200\?/);
	expect(store.saved).toHaveLength(1);
	expect(store.saved[0]?.revision).toBe('3');
	expect(store.saved[0]?.body.content.panels.map((p) => [p.id, p.width, p.height])).toEqual([
		['p2', 6, 2],
		['p3', 6, 4],
		['p1', 5, 3]
	]);
});

test('panels move and grow with the mouse, and Escape leaves all as it was', async ({ page }) => {
	await remember(page);
	await open(page, '/dashboards/200/edit');
	const handle = await page.getByRole('button', { name: /^Move First, place/ }).boundingBox();
	const target = await page.locator('[data-panel="p2"]').boundingBox();
	if (!handle || !target) throw new Error('nothing to drag');
	const drag = async (): Promise<void> => {
		await page.mouse.move(handle.x + 8, handle.y + 8);
		await page.mouse.down();
		await page.mouse.move(target.x + target.width * 0.8, target.y + 60, { steps: 6 });
	};
	await drag();
	await page.keyboard.press('Escape');
	await page.mouse.up();
	expect(await order(page)).toEqual(['p1', 'p2', 'p3']);
	await drag();
	await page.mouse.up();
	expect(await order(page)).toEqual(['p2', 'p1', 'p3']);

	const corner = await page.getByRole('button', { name: /^Size of Sites/ }).boundingBox();
	if (!corner) throw new Error('no corner');
	const rows = panel(page, 'Sites').getByRole('listitem');
	const before = await rows.count();
	await page.mouse.move(corner.x + 12, corner.y + 12);
	await page.mouse.down();
	await page.mouse.move(corner.x + 12 + 232, corner.y + 12 + 160, { steps: 6 });
	await page.mouse.up();
	await expect(page.getByRole('button', { name: /^Size of Sites/ })).toHaveAccessibleName(
		/8 of 12 columns, 6 steps high/
	);
	// More height is more rows.
	await expect.poll(() => rows.count()).toBeGreaterThan(before);
});

test('a dashboard from a template gets its panels, its form and its name', async ({ page }) => {
	const store = await remember(page);
	await open(page, '/dashboards/new');
	await expect(page.getByRole('link', { name: 'One router' })).toBeVisible();
	await accessible(page);
	await page.getByRole('link', { name: 'Empty' }).click();
	await expect(page.getByText('No panels yet.')).toBeVisible();
	await page.getByRole('button', { name: 'Add a panel' }).click();
	await page.getByRole('button', { name: 'Ranking' }).click();
	const form = page.getByRole('complementary');
	await form.getByLabel('Title').fill('Hosts by application');
	await expect(panel(page, 'Hosts by application')).toBeVisible();
	await form.getByLabel('By', { exact: true }).selectOption('Host');
	await form.getByLabel('And by').selectOption('Application');
	await expect(panel(page, 'Hosts by application')).toContainText(/s01-ws-010.example.com, /);
	await form.getByLabel('Measure').selectOption('Amount');
	await expect(panel(page, 'Hosts by application')).toContainText(/TB/);
	await accessible(page);
	await page.getByLabel('Name').fill('What hosts do');
	await page.getByRole('button', { name: 'Save', exact: true }).click();
	await expect(page).toHaveURL(/\/dashboards\/201\?/);
	await expect(page.getByRole('heading', { name: 'What hosts do' })).toBeVisible();
	const { body, method } = store.saved[0] ?? {};
	expect(method).toBe('POST');
	expect(body).toMatchObject({ name: 'What hosts do', shared: false, enabled: true });
	expect(body?.content.panels[0]).toMatchObject({
		visual: 'bars',
		query: { group_by: ['near.host', 'app'], measure: 'bytes' }
	});
});

test('a panel goes through every look, and each one draws', async ({ page }) => {
	await remember(page);
	await open(page, '/dashboards/200/edit');
	await page.getByRole('button', { name: 'Change Sites' }).click();
	const look = page.getByRole('complementary').getByLabel('Look');
	const names = await look.locator('option').allTextContents();
	expect(names.length).toBeGreaterThan(12);
	const sites = page.locator('[data-panel="p3"] .panel');
	for (const name of names) {
		await look.selectOption(name);
		await expect(sites).toHaveAttribute('aria-busy', 'false');
		await expect(sites.getByRole('alert')).toHaveCount(0);
		await expect(sites).not.toContainText('cannot draw');
	}
});

test('the form takes the keyboard, and gives it back to the panel', async ({ page }) => {
	await remember(page);
	await open(page, '/dashboards/200/edit');
	const change = page.getByRole('button', { name: 'Change Sites' });
	await change.press('Enter');
	await expect(page.getByRole('complementary').getByLabel('Title')).toBeFocused();
	await page.getByRole('button', { name: 'Close the form' }).press('Enter');
	await expect(change).toBeFocused();
	await expect(page.getByRole('complementary')).toHaveCount(0);
});

test('a panel can keep the selection of now, and the page does not change it', async ({ page }) => {
	const store = await remember(page);
	await open(page, '/dashboards/200/edit?is=app:106&t=7d');
	await page.getByRole('button', { name: 'Change Sites' }).click();
	const form = page.getByRole('complementary');
	await form.getByRole('checkbox', { name: 'Keeps its own selection and time' }).check();
	await form.getByRole('button', { name: 'Take selection and period of the page' }).click();
	await expect(form).toContainText('Period: Last 7 days');
	await expect(form.getByRole('listitem')).toContainText('Application');
	await page.getByRole('button', { name: 'Save', exact: true }).click();
	await expect(page).toHaveURL(/\/dashboards\/200\?/);
	expect(store.saved[0]?.body.content.panels[2]).toMatchObject({
		own_focus: true,
		query: { selection: [{ field: 'app', values: ['106'] }], time: { last: '7d' } }
	});
	// The page has another period now, so the panel says its own.
	await page.getByRole('button', { name: 'Last 7 days' }).click();
	await page.getByRole('button', { name: 'Last hour' }).click();
	await expect(page).toHaveURL(/t=1h/);
	await expect(panel(page, 'Sites')).toContainText(/last 7 days/);
});

for (const [theme, width] of [
	['federal', 390],
	['dark-cb', 900]
] as const)
	test(`the editor in ${theme} at ${width}`, async ({ page }) => {
		await remember(page);
		await open(page, '/dashboards/200/edit', { theme, width });
		await page.getByRole('button', { name: 'Change Sites' }).click();
		await expect(page.getByRole('complementary').getByLabel('Columns')).toBeVisible();
		await accessible(page);
		await noSidewaysScroll(page);
		await page.getByRole('button', { name: 'Move First back' }).press('Enter');
		expect(await order(page)).toEqual(['p2', 'p1', 'p3']);
	});
