/** First week: what each new router lacks, and what to type on it. */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { sent } from './admin.ts';
import { accessible, changes, headline, noSidewaysScroll, open, panel, says } from './open.ts';

type Schema = components['schemas'];
const page1 = '/admin/first-week';
const table = (page: Page) => panel(page, 'New routers').getByRole('table');

test('the page says how many need a fix, and opens the first one', async ({ page }) => {
	await open(page, page1);
	await expect(headline(page)).toHaveText('2 of 5 new routers need a fix');
	await expect(page.getByText('flo checks each router for its first 7 days.')).toBeVisible();
	const row = table(page).getByRole('row', { name: /s05-wan-r01/ });
	await expect(row).toContainText('S05, day 1');
	await expect(row).toContainText('30 minutes, not 60 seconds');
	await expect(row).toContainText('3 proposals');
	await expect(row.getByText('Not known')).toHaveCount(1); // no counters, and that is no Good
	await expect(table(page).getByRole('row', { name: /dc1-wan-r01/ })).toContainText(
		'98% of what its interfaces counted. Good: 90 to 102%'
	);
	const fix = panel(page, 's05-wan-r01: 2 things to fix');
	await expect(fix.getByRole('heading', { level: 3 }).first()).toHaveText(
		'1. Timeouts: 30 minutes, not 60 seconds'
	);
	await expect(fix.getByText('Give the router an SNMP credential.')).toBeVisible();
	await accessible(page);
	await table(page).getByRole('button', { name: 's06-wan-r01' }).click();
	await expect(panel(page, 's06-wan-r01: 1 thing to fix')).toContainText('No input interface');
	await table(page).getByRole('button', { name: 's01-wan-r01' }).click();
	await expect(panel(page, 's01-wan-r01: nothing to fix')).toContainText('Every check is good.');
	expect(new URL(page.url()).searchParams.get('router')).toBe('301');
});

test('the lines are for two makers, and a button copies them', async ({ page, context }) => {
	await context.grantPermissions(['clipboard-read', 'clipboard-write']);
	await open(page, page1);
	const fix = panel(page, 's05-wan-r01: 2 things to fix');
	const lines = fix.getByLabel('Lines to type: Timeouts');
	await expect(lines).toHaveValue(/^flow monitor FLO-V4\n cache timeout active 60/);
	await fix.getByRole('button', { name: 'Junos' }).click();
	await expect(lines).toHaveValue(/^set services flow-monitoring/);
	await fix.getByRole('button', { name: /^Copy/ }).click();
	await expect(page.getByText('The lines are copied.')).toBeVisible();
	expect(await page.evaluate(() => navigator.clipboard.readText())).toMatch(/^set services/);
});

test('without an answer to whether there is a router, the page says so', async ({ page }) => {
	await says(page, '/routers?*', {}, 503);
	await open(page, page1, { scene: 'state=empty' });
	await expect(panel(page, 'New routers').getByRole('alert')).toContainText('It did not work.');
});

test('without a router the page says the two next steps', async ({ page }) => {
	await says(page, '/routers?*', { items: [], total: 0 });
	await open(page, page1, { scene: 'state=empty' });
	await expect(headline(page)).toHaveText('No new router');
	const box = panel(page, 'New routers');
	await expect(box).toContainText('No router yet. When one sends, it shows here.');
	await expect(box.getByRole('listitem')).toHaveCount(2);
	await expect(box.getByRole('link', { name: 'Accept it' })).toHaveAttribute(
		'href',
		'/admin/routers'
	);
	await accessible(page);
});

test('with older routers only, the page offers all of them', async ({ page }) => {
	const asked: string[] = [];
	page.on('request', (r) => {
		if (r.url().includes('/routers/checks')) asked.push(new URL(r.url()).search);
	});
	await says(page, '/routers/checks', { items: [], total: 0, fix: 0, limits: [] });
	await open(page, page1);
	await panel(page, 'New routers').getByRole('button', { name: 'Show all' }).click();
	await expect(headline(page)).toHaveText('2 of 6 routers need a fix');
	expect(asked).toEqual(['', '?all=true']);
});

test('on a phone each router is a card', async ({ page }) => {
	await open(page, page1, { width: 390 });
	const box = panel(page, 'New routers');
	await expect(table(page)).toBeHidden();
	const card = box.getByRole('listitem').filter({ hasText: 's05-wan-r01' });
	await expect(card).toContainText('30 minutes, not 60 seconds');
	await expect(card).toContainText('5 of 8 checks');
	await expect(box.getByRole('listitem').filter({ hasText: 'dc1-wan-r01' })).toContainText(
		'8 of 8 checks'
	);
	await noSidewaysScroll(page);
	await accessible(page);
});

test('a long list shows 50 routers first, and draws each one once', async ({ page }) => {
	await changes<Schema['RouterChecksList']>(page, '/routers/checks', (list) => {
		const [one] = list.items;
		if (!one) throw new Error('no router');
		list.items = Array.from({ length: 120 }, (_, i) => ({
			...one,
			router: { ...one.router, id: `${9000 + i}`, name: `s${i}-wan-r01` }
		}));
		list.total = 120;
	});
	await open(page, page1);
	const box = panel(page, 'New routers');
	await expect(table(page).getByRole('row')).toHaveCount(51);
	await expect(box.locator('li')).toHaveCount(0);
	await box.getByRole('button', { name: 'Show more' }).click();
	await expect(table(page).getByRole('row')).toHaveCount(101);
	await page.setViewportSize({ width: 390, height: 844 });
	await expect(box.locator('table')).toHaveCount(0);
	await expect(box.locator('li')).toHaveCount(50);
	await expect(box).toContainText('50 of 120 shown.');
	await box.getByRole('button', { name: 'Show more' }).click();
	await box.getByRole('button', { name: 'Show more' }).click();
	await expect(box.locator('li')).toHaveCount(120);
	await expect(box.getByRole('button', { name: 'Show more' })).toHaveCount(0);
	await noSidewaysScroll(page);
});

test('a router that names no sampling is Good, and the page says so', async ({ page }) => {
	await changes<Schema['RouterChecksList']>(page, '/routers/checks', (list) => {
		const loss = list.items
			.find((r) => r.router.name === 's01-wan-r01')
			?.checks.find((c) => c.id === 'loss');
		if (loss) loss.text = 'Nothing is lost. The router names no sampling';
	});
	await open(page, page1);
	const row = table(page).getByRole('row', { name: /s01-wan-r01/ });
	await expect(row).toContainText('The router names no sampling');
	await expect(row).not.toContainText('Nothing is lost');
	await page.setViewportSize({ width: 390, height: 844 });
	const card = panel(page, 'New routers').getByRole('listitem').filter({ hasText: 's01-wan-r01' });
	await expect(card).toContainText('The router names no sampling');
});

test('only admins open it', async ({ page }) => {
	await open(page, page1, { scene: 'role=operator' });
	await expect(page.getByText('Only admins can open this page.')).toBeVisible();
});

test('an admin changes a limit of the checks, and brings the number back that flo came with', async ({
	page
}) => {
	const all = sent(page, 'PUT', '/check-limits');
	await changes<Schema['CheckLimits']>(page, '/check-limits', (l) => {
		l.revision = 4;
		Object.assign(l.items[2] ?? {}, { value: 110 }); // bytes-high
	});
	await open(page, '/admin/settings?show=limits');
	const box = panel(page, 'Limits of checks');
	const low = box.getByLabel('Bytes against the counter: lowest, %');
	await expect(low).toHaveValue('90');
	await expect(box.getByText('flo came with 102.')).toBeVisible();
	await expect(box.getByRole('button', { name: 'Save' })).toBeDisabled();
	await expect(box.getByRole('button', { name: /^Set back/ })).toHaveCount(1);
	await box.getByRole('button', { name: /^Set back/ }).click();
	await low.fill('85');
	await expect(box.getByRole('button', { name: /^Set back/ })).toHaveCount(1); // of the one that is typed
	await accessible(page);
	await box.getByRole('button', { name: 'Save' }).click();
	await expect(page.getByText('The limits are saved. flo judges by them now.')).toBeVisible();
	expect(all.map((r) => r.body)).toEqual([
		{
			items: [
				{ key: 'bytes-low', value: 85 },
				{ key: 'bytes-high', value: null }
			]
		}
	]);
	await low.fill('10');
	await box.getByRole('button', { name: 'Save' }).click(); // the browser refuses it: from 50 on
	expect(all).toHaveLength(1);
});

test('an interface counts only what comes from some sites', async ({ page }) => {
	await changes<Schema['InterfaceList']>(page, '/interfaces?*', (list) => {
		list.items = list.items.slice(0, 2);
		list.total = 2;
		for (const r of list.items) Object.assign(r, { role: 'hosts' });
		Object.assign(list.items[1] ?? {}, {
			only_sites: [201],
			only: [{ kind: 'site', id: '201', name: 'DC1' }]
		});
	});
	const asked: unknown[] = [];
	page.on('request', (r) => {
		if (r.method() === 'PUT' && r.url().includes('dry_run=true')) asked.push(r.postDataJSON());
	});
	await open(page, '/admin/interfaces');
	const rows = page.getByRole('region', { name: 'Interfaces' }).getByRole('table').getByRole('row');
	await expect(rows.nth(2)).toContainText('Only from DC1');
	const change = (i: number) => rows.nth(i).getByRole('button', { name: /Change/ });
	const form = page.getByRole('dialog');
	const from = form.getByRole('group', { name: 'Traffic enters here from' });
	const check = form.getByRole('button', { name: 'Check' });
	await change(1).click();
	await expect(check).toBeDisabled(); // nothing is changed yet
	await from.getByRole('button').click();
	await page.keyboard.press('Escape'); // closes the list, and not the form
	await expect(form.getByRole('searchbox')).toHaveCount(0);
	await from.getByRole('button').click();
	await form.getByRole('searchbox').fill('DC1');
	await form.getByRole('button', { name: /^DC1/, pressed: false }).click();
	await check.click();
	await expect.poll(() => asked).toEqual([{ only_sites: [201] }]);
	await form.getByLabel('On the far side is').selectOption('wan');
	await expect(from).toHaveCount(0); // any source, as each line to the WAN
	await form.getByRole('button', { name: 'Cancel' }).click();

	await change(2).click();
	await form.getByRole('button', { name: /^DC1.*, remove$/ }).click();
	await check.click();
	await expect.poll(() => asked.at(-1)).toEqual({ only_sites: [] });
});
