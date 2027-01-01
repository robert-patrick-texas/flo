/** A site that lies behind the firewall of another one, such as a DMZ or a VPN: where a person says it, and where it shows. */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { sent } from './admin.ts';
import { accessible, changes, open, panel, says } from './open.ts';

type Schema = components['schemas'];
const DC1 = { kind: 'site', id: '201', name: 'DC1', detail: 'Data center 1' };
/** S02 is a VPN behind DC1. */
const vpn = (page: Page) =>
	changes<Schema['SiteList']>(page, '/sites?*', (list) => {
		const s = list.items.find((x) => x.code === 'S02');
		if (s) Object.assign(s, { behind_ids: [201], behind: [DC1] });
	});

test('a person says whose firewall a site lies behind, and counts the past again', async ({
	page
}) => {
	await vpn(page);
	const asked: URL[] = [];
	page.on('request', (r) => {
		if (r.method() === 'PUT') asked.push(new URL(r.url()));
	});
	const all = sent(page, 'PUT', '/sites/101');
	await open(page, '/admin/places');
	const table = page.getByRole('region', { name: 'Sites' }).getByRole('table');
	await expect(table.getByRole('row', { name: /S02/ })).toContainText('DC1');
	await table.getByRole('button', { name: /Change.*S01/ }).click();
	const form = page.getByRole('dialog');
	const behind = form.getByRole('group', { name: 'DMZ or VPN at the firewall of' });
	await expect(form.getByLabel('Count stored flows again too')).toHaveCount(0); // it lies behind none
	await behind.getByRole('button', { name: 'None: an ordinary site' }).click();
	const find = behind.getByRole('searchbox');
	await find.fill('S0');
	const no = (code: RegExp) => behind.getByRole('button', { name: code });
	await expect(no(/^S01/)).toHaveAttribute('aria-disabled', 'true'); // itself
	await expect(no(/^S02/)).toHaveAttribute('aria-disabled', 'true'); // it lies behind another one
	await find.fill('DC');
	await no(/^DC1 Data/).click();
	await no(/^DC2 Data/).click(); // people come in at the nearest of the two
	await page.keyboard.press('Escape');
	await expect(behind.getByRole('button', { name: /remove$/ })).toHaveText([/DC1/, /DC2/]);
	await form.getByLabel('Count stored flows again too').check();
	const from = form.getByLabel('From');
	await from.fill('');
	await expect(form.getByText('Give a day and a time.')).toBeVisible();
	await expect(form.getByRole('button', { name: 'Check' })).toBeDisabled();
	await from.fill('2026-12-24T00:00');
	await accessible(page);
	await form.getByRole('button', { name: 'Check' }).click();
	await form.getByRole('button', { name: 'Save' }).click();
	await expect(page.getByText('S01 is saved.')).toBeVisible();
	expect(all.map((r) => r.dry)).toEqual([true, false]);
	expect(all[1]?.body).toMatchObject({ code: 'S01', behind_ids: [201, 202] });
	expect(asked.map((u) => u.searchParams.get('rebuild_from'))).toEqual([
		'2026-12-24T05:00:00.000Z',
		'2026-12-24T05:00:00.000Z'
	]);
});

test('the past of a site behind a firewall can be counted again later too', async ({ page }) => {
	await vpn(page);
	const all = sent(page, 'PUT', '/sites/102');
	const asked: (string | null)[] = [];
	page.on('request', (r) => {
		if (r.method() === 'PUT') asked.push(new URL(r.url()).searchParams.get('rebuild_from'));
	});
	await open(page, '/admin/places');
	await page
		.getByRole('button', { name: /Change.*S02/ })
		.first()
		.click();
	const form = page.getByRole('dialog');
	await expect(
		form
			.getByRole('group', { name: 'DMZ or VPN at the firewall of' })
			.getByRole('button', { name: /remove$/ })
	).toHaveText([/DC1/]);
	await form.getByLabel('Count stored flows again too').check(); // its ranges came after its gateway
	await form.getByLabel('From').fill('2026-12-24T00:00');
	await form.getByRole('button', { name: 'Check' }).click();
	await form.getByRole('button', { name: 'Save' }).click();
	await expect(page.getByText('S02 is saved.')).toBeVisible();
	expect(all[1]?.body).toMatchObject({ code: 'S02', behind_ids: [201] });
	expect(asked).toEqual(['2026-12-24T05:00:00.000Z', '2026-12-24T05:00:00.000Z']);
});

test('the page of the site says where it lies, and who counts it', async ({ page }) => {
	let counters: Schema['Ref'][] = [{ kind: 'router', id: '401', name: 'dc1-inside-r01' }];
	await says(page, '/routers?*site=101*', { items: [], total: 0 });
	await changes<Schema['SitePage']>(page, '/sites/101/page', (json) => {
		Object.assign(json.site, { behind_ids: [201], behind: [DC1] });
		json.counted_by = counters;
	});
	await open(page, '/sites/101');
	await expect(
		page.getByRole('link', { name: 'DMZ or VPN at the firewall of DC1' })
	).toHaveAttribute('href', /\/sites\/201/);
	await expect(panel(page, 'Its routers')).toContainText(
		'What this site sends counts at dc1-inside-r01, as it arrives from the firewall of DC1.'
	);
	await accessible(page);
	counters = [];
	await open(page, '/sites/101');
	await expect(panel(page, 'Its routers')).toContainText(
		'Nothing counts what this site sends: no router of DC1 has an interface with the role firewall.'
	);
});

test('Data quality says what to do about traffic from a firewall', async ({ page }) => {
	await changes<Schema['UnknownTrafficList']>(page, '/quality/unknown?*', (list) => {
		for (const r of list.items) {
			r.kind = 'from-firewall';
			r.detail =
				'A DMZ or a VPN? Say at its site whose firewall it lies behind, or give its link the role Users and servers (hosts). The rest was turned back there, and has counted already.';
		}
	});
	await open(page, '/quality');
	const table = page.getByRole('table', { name: 'Unknown traffic' });
	await expect(table).toContainText('From a firewall, not counted');
	await expect(table.getByRole('link', { name: /Its site/ }).first()).toHaveAttribute(
		'href',
		/\/admin\/places$/
	);
});
