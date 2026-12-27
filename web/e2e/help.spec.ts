/** What the header says of the page and of the network: the help, and the demo. */
import { expect, test, type Page } from '@playwright/test';
import { accessible, live, noSidewaysScroll, open } from './open.ts';

const VERSION = { version: '0.0.0', commit: 'made-up', time_zone: 'America/New_York' };
const demo = (page: Page, shown: () => boolean) =>
	page.route('**/api/v1/version', (r) => r.fulfill({ json: { ...VERSION, demo: shown() } }));

for (const [path, title] of [
	['/explore', 'Explore'],
	['/explore/compare', 'Two periods'],
	['/quality', 'Data quality'],
	['/admin/routers', 'Admin']
] as const)
	test(`the help of ${path}`, async ({ page }) => {
		await open(page, path, { width: path === '/quality' ? 390 : 1440 });
		await page.getByRole('button', { name: 'Help' }).click();
		const help = page.getByRole('dialog', { name: 'Help' });
		await expect(help.getByRole('heading')).toHaveText(title);
		await expect(help.getByRole('link')).toHaveAttribute('href', /docs\/guide\/[a-z-]+\.md$/);
		await noSidewaysScroll(page);
		await accessible(page);
		await page.keyboard.press('Escape');
		await expect(help).toBeHidden();
		await expect(page.getByRole('button', { name: 'Help' })).toBeFocused();
	});

test('an open page is loaded again when somebody shows the demo', async ({ page }) => {
	let shown = false;
	await demo(page, () => shown);
	const say = await live(page);
	await open(page, '/quality');
	await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
	await expect(page.getByText('Demo network')).toHaveCount(0);
	shown = true;
	await say('settings');
	await expect(page.locator('header').getByText('Demo network')).toBeVisible();
});

test('only an admin gets a link from the demo to Welcome', async ({ page }) => {
	await demo(page, () => true);
	await open(page, '/quality');
	await expect(page.getByRole('link', { name: 'Demo network' })).toHaveAttribute(
		'href',
		'/welcome'
	);
});

test('everybody else sees that it is the demo', async ({ page }) => {
	await demo(page, () => true);
	await open(page, '/quality', { scene: 'role=read-only' });
	await expect(page.locator('header').getByText('Demo network')).toBeVisible();
	await expect(page.getByRole('link', { name: 'Demo network' })).toHaveCount(0);
});

test('an admin of a flo that is not set up begins with Welcome', async ({ page }) => {
	const next = {
		key: 'places',
		title: 'Sites',
		state: 'next',
		detail: 'No site yet.',
		needed: true,
		page: '/admin/places'
	};
	await page.route('**/api/v1/welcome', (r) => r.fulfill({ json: { demo: false, steps: [next] } }));
	await open(page, '/');
	await expect(page).toHaveURL(/\/welcome$/);
});

test('everybody else begins with Explore', async ({ page }) => {
	await open(page, '/', { scene: 'role=operator' });
	await expect(page).toHaveURL(/\/explore/);
});
