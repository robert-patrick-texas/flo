/** The page of a server with all of its addresses, the one of a single address, and the field Server in the bar and in charts. */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import {
	accessible,
	bodies,
	changes,
	facts,
	headline,
	noSidewaysScroll,
	open,
	panel,
	quiet
} from './open.ts';
import { shown, start } from './wall.ts';
import { remember } from './boards.ts';

type Schema = components['schemas'];
const PAGE = '/enterprise-servers/*/page';
const about = (page: Page, some: Partial<Schema['EnterpriseServer']>) =>
	changes<Schema['EnterpriseServerPage']>(page, PAGE, (a) => Object.assign(a.server, some));

for (const [theme, width] of [
	['light', 390],
	['dark', 1440],
	['federal', 1440]
] as const)
	test(`the page of a server in ${theme} at ${width}`, async ({ page }) => {
		const questions = bodies<Schema['Focus']>(page, '/enterprise-servers/101/page');
		await open(page, '/enterprise-servers/101?t=24h', { theme, width });
		await expect(headline(page)).toHaveText(/^Payroll:\s+212 hosts at 14 sites used it/);
		await expect(page).toHaveTitle('Server Payroll · flo');
		await expect(page.locator('main')).toContainText('2 addresses');
		await expect(page.locator('main')).toContainText('Counted since Dec 15');
		const card = panel(page, 'Payroll');
		await expect(card).toContainText('198.18.100.20, TCP 8443');
		await expect(card).toContainText('Public at 203.0.113.80 443, by NAT');
		await expect(card).toContainText('DC2, Operations, servers, env=prod, payroll02.example.com');
		await expect(card).toContainText('Example Operator');
		expect(questions[0]?.selection).toEqual([{ field: 'server', op: 'is', values: ['101'] }]);
		await quiet(page);
		await noSidewaysScroll(page);
		await accessible(page);
	});

test('a server that the Internet reached and nobody marked says so', async ({ page }) => {
	await open(page, '/enterprise-servers/103');
	await expect(page.getByRole('status').filter({ hasText: 'not marked as public' })).toContainText(
		'14 clients on the Internet reached it in the past day'
	);
	await expect(page.getByText('no client on the Internet was seen')).toHaveCount(0);
	// The other way round: public, and nobody came.
	await open(page, '/enterprise-servers/101');
	await expect(
		page.getByText('It is public, and no client on the Internet was seen')
	).toBeVisible();
});

test('while its days are counted the page says so', async ({ page }) => {
	await about(page, { counted_since: null, counting: true });
	await open(page, '/enterprise-servers/101');
	await expect(page.getByText('Being counted', { exact: true })).toBeVisible();
	await page.unroute(`**/api/v1${PAGE}`);
	await about(page, { counting: true });
	await page.reload();
	await expect(page.getByText('Counted since Dec 15. Being counted again')).toBeVisible();
	await page.unroute(`**/api/v1${PAGE}`);
	await about(page, { counted_since: null, counting: false });
	await page.reload();
	await expect(page.getByText('Not counted yet', { exact: true })).toBeVisible();
});

test('a server that is gone gives one message', async ({ page }) => {
	await page.route(`**/api/v1${PAGE}`, (route) =>
		route.fulfill({
			status: 404,
			contentType: 'application/problem+json',
			json: {
				code: 'not_found',
				status: 404,
				title: 'There is no such server.',
				next: 'Look at the list.'
			}
		})
	);
	await open(page, '/enterprise-servers/9999');
	await expect(page.getByRole('alert')).toHaveCount(1);
	await expect(page.locator('main')).toContainText('There is no such server.');
});

test('the page of one address names the server that has it, and each leads to the other', async ({
	page
}) => {
	const server = { kind: 'server', id: '101', name: 'Payroll' };
	await changes<Schema['ServerPage']>(page, '/servers/*', (a) => (a.about.server = server));
	await facts(page, '/explain/address/*', { server });
	await open(page, '/enterprise-servers/101');
	await page.getByRole('button', { name: '198.18.100.20' }).click();
	await expect(page).toHaveURL(/\/servers\?/);
	expect(decodeURIComponent(page.url())).not.toContain('198.18.100.20');
	await expect(panel(page, '198.18.100.20').getByRole('link', { name: 'Payroll' })).toBeVisible();
	await page.getByRole('link', { name: 'One address of Payroll' }).click();
	await expect(page).toHaveURL(/\/enterprise-servers\/101\?/);
	await expect(headline(page)).toContainText('Payroll:');
});

test('Look up an address says its server', async ({ page }) => {
	await facts(page, '/explain/address/*', {
		server: { kind: 'server', id: '101', name: 'Payroll' }
	});
	await open(page, '/labels');
	await page
		.getByRole('searchbox')
		.or(page.getByLabel(/address/i))
		.first()
		.fill('198.18.100.20');
	await expect(page.locator('main').getByRole('link', { name: 'Payroll' })).toBeVisible();
});

test('the bar offers the servers, and its choice is a part of every question', async ({ page }) => {
	const asked = bodies<Schema['Query']>(page, '/query');
	await open(page, '/explore?t=1h');
	await page
		.getByRole('region', { name: 'Selection' })
		.getByRole('button', { name: 'Server', exact: true })
		.click();
	await page.getByRole('option', { name: 'Partner portal' }).click();
	await expect(page).toHaveURL(/is=server(:|%3A)102/);
	await expect(page.getByRole('button', { name: /Server Partner portal ?, remove/ })).toBeVisible();
	await expect(headline(page)).toContainText('Partner portal:');
	const term = { field: 'server', op: 'is', values: ['102'] };
	await expect
		.poll(() => asked.filter((q) => q.selection?.some((t) => t.values[0] === '102')).length)
		.toBeGreaterThan(3);
	expect(asked.at(-1)?.selection).toContainEqual(term);
	// From an address alone, the chip learns the name.
	await open(page, '/explore?is=far.server:103');
	await expect(
		page.getByRole('button', { name: /Server, other end File server S27/ })
	).toBeVisible();
});

test('Rankings by server count all of its traffic, and offer it only where flo knows it', async ({
	page
}) => {
	const asked = bodies<Schema['Query']>(page, '/query');
	const refused: string[] = [];
	page.on('response', (r) => void (r.status() === 422 && refused.push(r.url())));
	await open(page, '/explore/rankings');
	const rank = page.getByLabel('Rank');
	const by = page.getByLabel('By', { exact: true });
	await rank.selectOption('Server');
	const list = panel(page, 'Server: in and out together');
	await expect(list).toContainText('Payroll');
	await expect(list).toContainText('Each with all of its own traffic.');
	expect(asked.find((q) => q.group_by?.[0] === 'near.server')?.both_ends).toBe(true);
	await expect(by.locator('option')).toHaveText([
		'In and out together',
		'Most received',
		'Most sent'
	]);
	await expect(list.getByRole('link').first()).toHaveAttribute(
		'href',
		/\/(enterprise-)?servers\/101\?/
	);
	await rank.selectOption('Site');
	await by.selectOption('Sent to the most hosts');
	await expect(rank.locator('option', { hasText: 'Server' })).toHaveCount(0);
	for (const [where, there] of [
		['is=site:101', 2],
		['is=router:301', 0],
		['is=label:101', 0]
	] as const) {
		await open(page, `/explore/rankings?${where}`);
		await expect(rank.locator('option', { hasText: /server/i })).toHaveCount(there);
	}
	expect(refused).toEqual([]);
});

test('the row without a server cannot be chosen', async ({ page }) => {
	await open(page, '/explore/rankings?by=near.server&is=site:101');
	const list = panel(page, 'Server: in and out together');
	await list.getByText('No server').click();
	await expect(page.getByText('Traffic without a server cannot be chosen.')).toBeVisible();
	await expect(page).not.toHaveURL(/server(:|%3A)0/);
});

test('lists of hosts and sites count each with all of its own traffic, and parts of a whole do not', async ({
	page
}) => {
	const asked = bodies<Schema['Query']>(page, '/query');
	const SAYS = 'Each with all of its own traffic. What two of them exchange is in both rows.';
	await open(page, '/explore');
	for (const name of ['Busiest sites', 'Busiest hosts', 'Sites and data centers'])
		await expect(panel(page, name)).toContainText(SAYS);
	for (const path of [
		'/explore/shares',
		'/explore/time?by=near.site',
		'/explore/sankey',
		'/explore/heatmap?rows=near.site',
		'/explore/compare?by=near.site'
	]) {
		await open(page, path);
		await quiet(page);
		await expect(page.getByText(SAYS)).toHaveCount(0);
	}
	const both = new Set(asked.filter((q) => q.both_ends).map((q) => q.group_by?.join()));
	expect([...both].sort()).toEqual(['near.host', 'near.site']);
	expect(asked.filter((q) => q.both_ends && q.kind !== 'ranking')).toEqual([]);
	// With a place chosen the API says that nothing changes, and so does the page.
	await open(page, '/explore/rankings?by=near.host&is=site:101');
	await expect(panel(page, 'Host: in and out together')).toContainText('In');
	await expect(page.getByText(SAYS)).toHaveCount(0);
	await open(page, '/explore/rankings');
	const list = panel(page, 'Site: in and out together');
	await expect(list).not.toContainText('stands at the field site');
	await list.getByRole('button', { name: /^Menu/ }).click();
	await page.getByRole('button', { name: 'Explain these numbers' }).click();
	await expect(page.getByRole('dialog')).toContainText('each row has all of its own traffic');
});

test('dashboards and the wall count the lists in the same way, and not the shares', async ({
	page
}) => {
	const asked = bodies<Schema['Query']>(page, '/query');
	await open(page, '/dashboards/100');
	await expect(panel(page, 'Busiest sites')).toContainText(
		'What two of them exchange is in both rows.'
	);
	await expect(panel(page, 'Sites on the map')).toContainText('Each with all of its own traffic.');
	await quiet(page);
	for (const q of asked)
		expect(q.both_ends ?? false, JSON.stringify(q)).toBe(
			q.kind === 'ranking' &&
				q.measure !== 'hosts' &&
				!q.order?.startsWith('change') &&
				['near.site', 'near.host'].includes(q.group_by?.join() ?? '')
		);
	expect(asked.some((q) => q.both_ends)).toBe(true);
	asked.length = 0;
	await start(page, '/wall/100');
	await page.keyboard.press('ArrowRight');
	await expect(page.getByText('The line below a site is all of its own traffic')).toBeVisible();
	expect(asked.some((q) => q.both_ends && q.limit === 500 && q.trend)).toBe(true);
	// On the map of the wall the sentence stands below the key, and not on it.
	for (let i = 0; i < 3; i++) await page.keyboard.press('ArrowRight');
	const map = shown(page).getByRole('region', { name: 'Sites on the map' });
	const says = map.getByText('Each with all of its own traffic.');
	await expect(says).toBeVisible();
	const [key, below] = [
		await map.getByText('With Internet access').boundingBox(),
		await says.boundingBox()
	];
	expect(below?.y).toBeGreaterThanOrEqual((key?.y ?? Infinity) + (key?.height ?? 0));
});

test('the editor of a dashboard offers the server only beside what flo counts by server', async ({
	page
}) => {
	const refused: string[] = [];
	page.on('response', (r) => void (r.status() === 422 && refused.push(r.url())));
	const store = await remember(page);
	await open(page, '/dashboards/200/edit');
	await page.getByRole('button', { name: 'Change Sites' }).click();
	const form = page.getByRole('complementary');
	const by = form.getByLabel('By', { exact: true });
	const and = form.getByLabel('And by');
	const measure = form.getByLabel('Measure');
	await by.selectOption('Server');
	await expect(panel(page, 'Sites')).toContainText('Payroll');
	await expect(measure.locator('option', { hasText: 'Different hosts' })).toHaveCount(0);
	await expect(and.locator('option', { hasText: 'Host' })).toHaveCount(0);
	await and.selectOption('Application');
	await expect(panel(page, 'Sites')).toContainText(/Payroll, /);
	await by.selectOption('Host');
	await expect(and.locator('option', { hasText: 'Server' })).toHaveCount(0);
	await and.selectOption('Nothing more');
	await measure.selectOption('Different hosts');
	await expect(by.locator('option', { hasText: 'Server' })).toHaveCount(0);
	await measure.selectOption('Rate');
	await by.selectOption('Server');
	await quiet(page);
	await page.getByRole('button', { name: 'Save', exact: true }).click();
	await expect(page).toHaveURL(/\/dashboards\/200\?/);
	expect(store.saved[0]?.body.content.panels[2]?.query).toMatchObject({
		group_by: ['near.server']
	});
	expect(refused).toEqual([]);
});
