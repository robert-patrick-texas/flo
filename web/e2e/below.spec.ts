/** flo below a path of a site, as a proxy gives it: https://example.com/flo/. Nothing may lead out of the path. */
import { expect, test, type Page } from '@playwright/test';
import { open, HOME } from './open.ts';

const PAGES = [
	'/explore',
	'/explore/map',
	'/explore/conversations',
	'/dashboards',
	'/dashboards/100',
	'/dashboards/new',
	'/insight/internet',
	'/insight/security',
	'/insight/capacity',
	'/insight/relationships',
	'/insight/path',
	'/insight/tunnels',
	'/investigations',
	'/investigations/100',
	'/labels',
	'/applications',
	'/organizations',
	'/enterprise-servers',
	'/enterprise-servers/101',
	'/host-names',
	'/quality',
	'/alerts',
	'/sites/101',
	'/routers/301',
	'/interfaces/501',
	'/apps/106',
	'/servers',
	'/hosts',
	'/wall',
	'/welcome',
	'/admin',
	'/admin/routers',
	'/admin/routers/301',
	'/admin/interfaces',
	'/admin/circuits',
	'/admin/places',
	'/admin/addresses',
	'/admin/imports',
	'/admin/imports/42',
	'/admin/sources',
	'/admin/conflicts',
	'/admin/disabled',
	'/admin/dashboards',
	'/admin/users',
	'/admin/tokens',
	'/admin/audit',
	'/admin/settings',
	'/admin/jobs'
];

/** Every request of the page that is not below /flo/. */
function strays(page: Page): string[] {
	const all: string[] = [];
	page.on('request', (r) => {
		const { origin, pathname } = new URL(r.url());
		if (origin === HOME && !pathname.startsWith('/flo/')) all.push(pathname);
	});
	return all;
}
const settled = (page: Page): Promise<void> =>
	expect(page.locator('[aria-busy="true"]')).toHaveCount(0);

for (const path of PAGES)
	test(`${path} stays below the path`, async ({ page }) => {
		const out = strays(page);
		await open(page, '/flo' + path);
		await expect(page.locator('main')).toBeVisible();
		await settled(page);
		const links = await page
			.locator('a[href]')
			.evaluateAll((all) => all.map((a) => a.getAttribute('href') ?? ''));
		expect(links.filter((a) => a.startsWith('/') && !a.startsWith('/flo/'))).toEqual([]);
		expect(links.filter((a) => a.startsWith('/flo/flo/'))).toEqual([]);
		expect(new URL(page.url()).pathname).toMatch(/^\/flo\//);
		expect(out).toEqual([]);
	});

test('the root leads to the first page, and the menu to the others', async ({ page }) => {
	const out = strays(page);
	await open(page, '/flo/', { scene: 'role=operator' });
	await expect(page).toHaveURL(/\/flo\/explore/);
	const menu = page.getByRole('navigation', { name: 'Pages' });
	await menu.getByRole('link', { name: 'Dashboards' }).click();
	await expect(page).toHaveURL(/\/flo\/dashboards/);
	await expect(menu.getByRole('link', { name: 'Dashboards' })).toHaveAttribute(
		'aria-current',
		'page'
	);
	await page.goBack();
	await expect(page).toHaveURL(/\/flo\/explore/);
	await page.reload();
	await expect(page.locator('main h1')).toBeVisible();
	expect(out).toEqual([]);
});

test('a server leads to its page below the path, and so does an address of it', async ({
	page
}) => {
	const out = strays(page);
	await open(page, '/flo/published-servers');
	await expect(page).toHaveURL(/\/flo\/enterprise-servers$/);
	await page.getByRole('link', { name: 'Payroll' }).first().click();
	await expect(page).toHaveURL(/\/flo\/enterprise-servers\/101\?/);
	await settled(page);
	await page.getByTitle('Open the page of this address').first().click();
	await expect(page).toHaveURL(/\/flo\/servers\?/);
	await settled(page);
	expect(out).toEqual([]);
});

test('what flo stores has no path in it, and the link that a person gets has', async ({ page }) => {
	const out = strays(page);
	await open(page, '/flo/explore/map');
	const asked = page.waitForRequest((r) => r.url().endsWith('/shares') && r.method() === 'POST');
	await page.getByRole('button', { name: 'Share' }).click();
	expect(((await asked).postDataJSON() as { page: string }).page).toBe('/explore/map');
	const link = page.getByRole('textbox', { name: /link/i });
	await expect(link).toHaveValue(/^http:\/\/127\.0\.0\.1:8480\/flo\/s\//);
	await page.goto(await link.inputValue());
	await expect(page).toHaveURL(/\/flo\/explore/);
	expect(out).toEqual([]);
});

test('a person who is not signed in comes back to the page after signing in', async ({ page }) => {
	const out = strays(page);
	let inside = false;
	await page.route('**/api/v1/session', async (route) => {
		if (route.request().method() === 'POST') inside = true;
		if (inside) return route.continue();
		await route.fulfill({
			status: 401,
			json: {
				code: 'not_signed_in',
				status: 401,
				title: 'You are not signed in.',
				next: 'Sign in.'
			}
		});
	});
	await open(page, '/flo/quality?t=1h');
	await expect(page).toHaveURL(/\/flo\/login\?to=%2Fquality%3Ft%3D1h/);
	await page.getByLabel('Name').fill('example-admin');
	await page.getByLabel('Password').fill('made up for this test');
	await page.getByRole('button', { name: 'Sign in' }).click();
	await expect(page).toHaveURL(/\/flo\/quality\?t=1h/);
	expect(out).toEqual([]);
});
