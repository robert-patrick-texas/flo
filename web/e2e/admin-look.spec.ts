/** Every page of Admin: three roles, the states of its lists, three themes, three widths, and axe. */
import { expect, test } from '@playwright/test';
import { accessible, noSidewaysScroll, open } from './open.ts';

/** Each page with words that stand on it when it is here, and the route of its main list. */
const PAGES: readonly [path: string, words: string | RegExp, operation: string][] = [
	['/admin', 's01-wan-r01', 'listRouters'],
	['/admin/routers', '192.0.2.77', 'listRouters'],
	['/admin/routers/301', 'NetFlow 9', 'getRouterReport'],
	['/admin/first-week', 's05-wan-r01', 'listRouterChecks'],
	['/admin/interfaces', 'Te0/0/0', 'listInterfaces'],
	['/admin/circuits', 'S01 main', 'listCircuits'],
	['/admin/snmp', 'v3', 'listSnmpCredentials'],
	['/admin/places', 'S01', 'listSites'],
	['/admin/places?show=regions', 'West', 'listRegions'],
	['/admin/places?show=locations', /Site 101|S01/, 'listLocations'],
	['/admin/addresses', /\d+\.\d+\.\d+\.\d+\/\d+/, 'listRanges'],
	['/admin/addresses?show=entries', 'site S01', 'listRangeEntries'],
	['/admin/imports', 'ranges.csv', 'listImports'],
	['/admin/imports/12', 'Waits for a yes', 'getImport'],
	['/admin/sources', 'Palo Alto firewall', 'listSources'],
	['/admin/conflicts', 'facilities', 'listConflicts'],
	['/admin/users', 'Last sign-in', 'listAccounts'],
	['/admin/tokens', 'Made by', 'listTokens'],
	['/admin/audit', 'Contractors', 'listAudit'],
	['/admin/settings', 'Published settings', 'listSettingsVersions'],
	['/admin/settings?show=options', 'retention.flow_days', 'listOptions'],
	['/admin/settings?show=limits', 'VPN: TLS, lowest', 'getCheckLimits'],
	['/admin/settings?show=links', 'A router in hirdir', 'getToolLinks'],
	['/admin/jobs', 'Asked for', 'listJobs'],
	['/admin/disabled', 'What it still does', 'listDisabled'],
	['/admin/dashboards', 'Network today', 'listDashboards']
];

for (const [path, words, operation] of PAGES) {
	for (const { theme, width } of [
		{ theme: 'light', width: 390 },
		{ theme: 'light', width: 768 },
		{ theme: 'light', width: 1440 },
		{ theme: 'dark', width: 1440 },
		{ theme: 'federal', width: 390 }
	])
		test(`${path} in ${theme} at ${width}`, async ({ page }) => {
			await open(page, path, { theme, width });
			const content = page.locator('main .content');
			// A phone leaves some columns out, but never the page.
			if (width > 760) await expect(content.getByText(words).first()).toBeVisible();
			else await expect(content.getByRole('heading', { level: 1 })).toBeVisible();
			await expect(page.getByRole('status').filter({ hasText: 'Loading' })).toHaveCount(0);
			await noSidewaysScroll(page);
			// A list scrolls inside its box: a page is not as long as its list.
			expect(await page.evaluate(() => document.documentElement.scrollHeight)).toBeLessThan(5000);
			await accessible(page);
		});

	test(`${path} says when it failed, and tries again`, async ({ page, context }) => {
		await open(page, path, { scene: `state=failed,only=${operation}` });
		await expect(page.getByRole('alert').first()).toContainText(
			'The flow database does not answer.'
		);
		await accessible(page);
		await context.clearCookies();
		await page.getByRole('button', { name: 'Try again' }).first().click();
		await expect(page.locator('main .content').getByText(words).first()).toBeVisible();
	});
}

test('an empty list says what to do next', async ({ page }) => {
	for (const [path, words] of [
		['/admin/routers', 'No router yet. Add one, or accept a sender above.'],
		['/admin/routers', 'No unknown address sends to flo.'],
		['/admin/circuits', 'No circuit yet. Add one, or import a file.'],
		['/admin/snmp', 'flo asks no router over SNMP until you add one.'],
		['/admin/conflicts', 'All sources agree.'],
		['/admin/disabled', 'Nothing is disabled.']
	] as const) {
		await open(page, path, { scene: 'state=empty' });
		await expect(page.getByText(words)).toBeVisible();
	}
	await accessible(page);
});

for (const role of ['read-only', 'operator'])
	test(`${role} learns that Admin is for admins, and the page asks nothing`, async ({ page }) => {
		const asked: string[] = [];
		page.on('request', (r) => asked.push(new URL(r.url()).pathname));
		for (const path of ['/admin', '/admin/users', '/admin/routers/301', '/admin/audit']) {
			await open(page, path, { scene: `role=${role}` });
			await expect(page.getByText('Only admins can open this page.')).toBeVisible();
			await expect(page.getByRole('navigation', { name: 'Admin' })).toHaveCount(0);
		}
		await expect(page.getByRole('link', { name: 'Admin', exact: true })).toHaveCount(0);
		expect(
			asked.filter(
				(p) => /accounts|collectors|audit|routers|senders/.test(p) && p.startsWith('/api')
			)
		).toEqual([]);
		await accessible(page);
	});

test('the menu leads to every page, also on a phone', async ({ page }) => {
	await open(page, '/admin', { width: 390 });
	await page.getByRole('button', { name: 'Admin: Collector health' }).click();
	const menu = page.getByRole('navigation', { name: 'Admin' });
	await expect(menu.getByRole('link')).toHaveCount(18);
	await menu.getByRole('link', { name: 'Users' }).click();
	await expect(page.getByRole('heading', { level: 1, name: 'Users' })).toBeVisible();
	await expect(page.getByRole('button', { name: 'Admin: Users' })).toBeVisible();
	await expect(menu).toHaveCount(0);
});

test('a finger finds everything: what it touches is 40 high', async ({ browser }) => {
	const context = await browser.newContext({ hasTouch: true, isMobile: true });
	const page = await context.newPage();
	for (const path of ['/quality', '/admin/routers', '/admin/interfaces', '/admin/sources']) {
		await open(page, path, { width: 390 });
		await expect(page.getByRole('status').filter({ hasText: 'Loading' })).toHaveCount(0);
		const low = await page.evaluate(() =>
			[...document.querySelectorAll('main button, main select, main input:not([type=checkbox])')]
				.filter((b) => b.getClientRects().length > 0 && b.getBoundingClientRect().height < 39.5)
				.map((b) => `${b.className} ${b.textContent}`)
		);
		expect(low, path).toEqual([]);
	}
	await context.close();
});
