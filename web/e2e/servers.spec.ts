/** Servers under Definitions: what each role sees and may do, the groups, and each kind of Public. */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { accessible, changes, noSidewaysScroll, open, quiet } from './open.ts';
import { group, LIST, rows } from './servers.ts';

type Schema = components['schemas'];
type Server = Schema['EnterpriseServer'];
/** The first server of the mock API with these facts, alone. */
const one = (page: Page, facts: Partial<Server>, entry: Partial<Schema['ServerEntry']> = {}) =>
	changes<Schema['EnterpriseServerList']>(page, LIST, (list) => {
		list.items = list.items.slice(0, 1).map((s) => ({
			...s,
			entries: s.entries.slice(0, 1).map((e) => ({ ...e, ...entry })),
			...facts
		}));
		list.total = 1;
	});

for (const [theme, width] of [
	['light', 390],
	['light', 768],
	['light', 1024],
	['dark', 1440],
	['darkcb', 1440],
	['federal', 390],
	['federal', 1440]
] as const)
	test(`the list in ${theme} at ${width}`, async ({ page }) => {
		await open(page, '/enterprise-servers', { theme, width });
		await expect(page.getByRole('heading', { level: 1 })).toHaveText('Servers');
		await expect(page).toHaveTitle('Servers · flo');
		await expect(rows(page)).toHaveCount(4);
		await quiet(page);
		await noSidewaysScroll(page);
		await accessible(page);
	});

test('a server at two sites stands under both, and the totals count it once', async ({ page }) => {
	await open(page, '/enterprise-servers');
	await expect(page.getByText('3 at 3 sites')).toBeVisible();
	await expect(group(page, 'DC1')).toContainText('2 servers, 497 GB in the past day');
	const at = (site: string) =>
		page.getByRole('region', { name: `Servers: ${site}` }).getByRole('row', { name: /Payroll/ });
	await expect(at('DC1')).toContainText('198.18.100.20 8443');
	await expect(at('DC1')).toContainText('Also at DC2');
	await expect(at('DC1')).toContainText('203.0.113.80 443');
	await expect(at('DC1')).toContainText(/812 GB\s*at all its sites/);
	await expect(at('DC1')).toContainText('Example Operator, Dec 20');
	await expect(at('DC2')).toContainText('198.18.101.20 443, 8000-8100');
	await expect(at('DC2')).toContainText('Also at DC1');
	await expect(at('DC2')).not.toContainText('203.0.113.80');
	await expect(page.getByRole('row', { name: /Partner portal/ })).toContainText(
		'At its own address'
	);
	await expect(page.getByRole('row', { name: /File server S27/ })).toContainText(
		/Reached, not marked\s*14 Internet clients in the past day/
	);
	// A group that somebody closes stays closed.
	await group(page, 'DC1').click();
	await expect(rows(page)).toHaveCount(2);
	await expect(page.getByRole('button', { name: /^Name/ })).toBeVisible();
});

test('the finding stands only at a site where an address is not marked', async ({ page }) => {
	await changes<Schema['EnterpriseServerList']>(page, LIST, (list) => {
		for (const s of list.items) s.reached = 3;
	});
	const at = (site: string) =>
		page.getByRole('region', { name: `Servers: ${site}` }).getByRole('row', { name: /Payroll/ });
	for (const width of [1440, 390]) {
		await open(page, '/enterprise-servers', { width });
		await expect(at('DC2')).toContainText(/Reached, not marked\s*3 Internet clients/);
		await expect(at('DC1')).toContainText('203.0.113.80 443');
		await expect(at('DC1')).not.toContainText('Reached');
	}
});

test('the groups and the filter stand in the address of the page', async ({ page }) => {
	const asked: string[] = [];
	page.on('request', (r) => {
		const url = new URL(r.url());
		if (url.pathname.endsWith('/enterprise-servers')) asked.push(url.search);
	});
	await open(page, '/enterprise-servers');
	await page.getByLabel('Group by').selectOption('Organization');
	await expect(page).toHaveURL(/\?group=organization$/);
	await expect(group(page, 'Operations')).toContainText('3 servers');
	await page.getByLabel('Group by').selectOption('None');
	await expect(page.getByRole('region', { name: 'Servers' }).locator('tbody tr')).toHaveCount(3);
	await expect(page.getByText('Also at')).toHaveCount(0);
	for (const [name, filter] of [
		['Public', 'public=yes'],
		['Not public', 'public=no'],
		['Reached and not marked', 'public=finding'],
		['Ended', 'ended=true']
	] as const) {
		await page.getByLabel('Show').selectOption(name);
		await expect.poll(() => asked.at(-1)).toContain(filter);
	}
	await expect(page.getByText('No server has ended.')).toBeVisible();
	await page.getByLabel('Show').selectOption('In use');
	await page.getByLabel(/^Find/).fill('payroll');
	await expect.poll(() => asked.at(-1)).toContain('find=payroll');
});

for (const [role, may, removes, nothing] of [
	['read-only', false, false, 'No server is in use. Operators and admins can add one.'],
	['operator', true, false, 'No server is in use. Add one.'],
	['admin', true, true, 'No server is in use. Add one, or import a file.']
] as const)
	test(`${role} sees the list, and only the buttons of the role`, async ({ page, context }) => {
		const asked: string[] = [];
		page.on('request', (r) => asked.push(new URL(r.url()).pathname));
		// The addresses of before lead here, whoever opens them, and keep the selection.
		for (const old of ['/admin/servers', '/published-servers']) {
			await open(page, `${old}?is=site:114`, { scene: `role=${role}` });
			await expect(page).toHaveURL(/\/enterprise-servers\?is=site(:|%3A)114$/);
		}
		await expect(rows(page)).toHaveCount(4);
		const menu = page.getByRole('navigation', { name: 'Pages' });
		await menu.getByRole('button', { name: 'Definitions' }).click();
		await expect(menu.getByRole('link', { name: 'Servers', exact: true })).toHaveAttribute(
			'aria-current',
			'page'
		);
		await page.keyboard.press('Escape');
		const main = page.locator('main');
		await expect(main.getByRole('link', { name: /^Show traffic/ })).toHaveCount(4);
		await expect(main.getByRole('button', { name: 'Add a server' })).toHaveCount(may ? 1 : 0);
		await expect(main.getByRole('button', { name: /^Change/ })).toHaveCount(may ? 4 : 0);
		await expect(main.getByRole('button', { name: /^Delete/ })).toHaveCount(removes ? 4 : 0);
		await expect(main.getByRole('link', { name: 'Import a file' })).toHaveCount(removes ? 1 : 0);
		await accessible(page);
		expect(asked.filter((p) => /\/api\/v1\/(accounts|audit|imports|jobs|sources)/.test(p))).toEqual(
			[]
		);
		await context.clearCookies();
		await open(page, '/enterprise-servers', { scene: `role=${role},state=empty` });
		await expect(main.getByText(nothing, { exact: true })).toBeVisible();
	});

test('the page says when it failed, and tries again', async ({ page, context }) => {
	await open(page, '/enterprise-servers', { scene: 'state=failed,only=listEnterpriseServers' });
	await expect(page.getByRole('alert').first()).toContainText('The flow database does not answer.');
	await context.clearCookies();
	await page.getByRole('button', { name: 'Try again' }).first().click();
	await expect(rows(page)).toHaveCount(4);
	// Without the lines of the sites the list is still there. Only their traffic is not.
	await open(page, '/enterprise-servers', { scene: 'state=failed,only=listServerSites' });
	await expect(rows(page)).toHaveCount(4);
	await expect(group(page, 'DC1')).toHaveText(/DC1\s+2 servers$/);
});

const banner = (page: Page) =>
	page.getByRole('status').filter({ hasText: 'flo is counting the stored days by server.' });

test('while the days are counted the list says so, and never 0', async ({ page }) => {
	await one(page, { counted_since: null, bytes_day: null, counting: true });
	await changes<Schema['ServerSiteList']>(page, '/enterprise-servers/sites*', (list) => {
		list.items = list.items.slice(0, 1).map((l) => ({ ...l, servers: 1, bytes_day: null }));
	});
	await open(page, '/enterprise-servers');
	await expect(banner(page)).toBeVisible();
	await expect(rows(page)).toHaveText(/Being counted/);
	await expect(group(page, 'DC1')).toContainText('1 server, traffic being counted');
	await expect(page.locator('main')).not.toContainText('0 bytes');
});

test('before the first flow nothing is counted, and the page does not say that flo counts', async ({
	page
}) => {
	await one(page, { counted_since: null, bytes_day: null, counting: false });
	await changes<Schema['ServerSiteList']>(page, '/enterprise-servers/sites*', (list) => {
		list.items = list.items.slice(0, 1).map((l) => ({ ...l, servers: 1, bytes_day: null }));
	});
	let asked = 0;
	page.on('request', (r) => (asked += r.url().includes('/api/v1/enterprise-servers') ? 1 : 0));
	await page.clock.install({ time: '2026-12-26T15:00:40Z' });
	await open(page, '/enterprise-servers');
	await expect(rows(page)).toHaveText(/Not counted yet/);
	await expect(group(page, 'DC1')).toContainText('1 server, traffic not counted yet');
	await expect(banner(page)).toHaveCount(0);
	const before = asked;
	await page.clock.runFor(60_000);
	expect(asked).toBe(before);
});

test('while the days are counted one small question asks again, and the list once at the end', async ({
	page
}) => {
	let counting = true;
	await changes<Schema['EnterpriseServerList']>(page, LIST, (list) => {
		for (const s of list.items)
			Object.assign(s, { counting, ...(counting ? {} : { bytes_day: 5e9 }) });
	});
	const asked: string[] = [];
	page.on('request', (r) => {
		const { pathname, searchParams } = new URL(r.url());
		if (pathname.includes('/api/v1/enterprise-servers'))
			asked.push(pathname.endsWith('/sites') ? 'sites' : (searchParams.get('limit') ?? ''));
	});
	await page.clock.install({ time: '2026-12-26T15:00:40Z' });
	await open(page, '/enterprise-servers');
	await expect(rows(page)).toHaveCount(4);
	await expect(banner(page)).toBeVisible();
	asked.length = 0;
	for (let i = 1; i <= 2; i++) {
		await page.clock.runFor(15_000);
		await expect.poll(() => asked).toHaveLength(i);
	}
	expect(asked).toEqual(['1', '1']);
	counting = false;
	await page.clock.runFor(15_000);
	await expect(banner(page)).toHaveCount(0);
	await expect(rows(page).first()).toContainText('5.00 GB');
	await page.clock.runFor(60_000);
	expect(asked.filter((a) => a !== '1').sort()).toEqual(['500', 'sites']);
});

test('an end, a source and an address in no known site', async ({ page }) => {
	await one(
		page,
		{ to: '2026-12-24T05:00:00Z', source: 'palo-alto' },
		{ site: { kind: 'site', id: '2', name: 'not known' }, public: 'no' }
	);
	await open(page, '/enterprise-servers');
	await expect(rows(page)).toContainText('Until Thu, Dec 24, 00:00');
	await expect(rows(page)).toContainText('Palo Alto');
	await expect(group(page, 'No site')).toBeVisible();
	await page.getByRole('button', { name: /^Delete/ }).click();
	await expect(page.getByRole('dialog')).toContainText('give it an end instead');
});

test('a row leads to its page and to its traffic, by its number', async ({ page }) => {
	const asked: Schema['Query'][] = [];
	page.on('request', (r) => {
		if (r.url().endsWith('/api/v1/query')) asked.push(r.postDataJSON() as Schema['Query']);
	});
	await open(page, '/enterprise-servers?t=24h');
	await page.getByRole('link', { name: 'Show traffic of Payroll' }).first().click();
	await expect(page).toHaveURL(/\/explore\?is=server(:|%3A)101&t=24h$/);
	await expect(page.getByRole('heading', { level: 1 })).toContainText('Payroll:');
	// Some panels add a term of their own, and any of them can ask last.
	expect(asked.map((q) => q.selection)).toContainEqual([
		{ field: 'server', op: 'is', values: ['101'] }
	]);
	await page.goBack();
	await page.getByRole('link', { name: 'Payroll', exact: true }).first().click();
	await expect(page).toHaveURL(/\/enterprise-servers\/101\?is=server(:|%3A)101&t=24h$/);
});

test('a long name and long addresses stay in sight on a phone', async ({ page }) => {
	await one(
		page,
		{ name: 'The portal for the partners in the north' },
		{
			range: '2001:db8:4321:8765:cba9:0fed:4321:8765',
			public: 'other',
			public_address: '2001:db8:1234:5678:9abc:def0:1234:5678'
		}
	);
	for (const width of [360, 390]) {
		await open(page, '/enterprise-servers', { width });
		await expect(rows(page)).toContainText('2001:db8:1234:5678');
		for (const name of [/^Change/, /^Delete/]) {
			const button = rows(page).getByRole('button', { name });
			await button.scrollIntoViewIfNeeded();
			await expect(button).toBeInViewport({ ratio: 1 });
		}
		const list = page.getByRole('region', { name: /^Servers: / });
		expect(await list.evaluate((e) => e.scrollWidth - e.clientWidth)).toBeLessThanOrEqual(0);
		await noSidewaysScroll(page);
	}
});
