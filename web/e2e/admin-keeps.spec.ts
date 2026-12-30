/** A change of one field changes that field alone, and no key that is held saves what nobody has read. */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { sent } from './admin.ts';
import { accessible, changes, open } from './open.ts';

type Schema = components['schemas'];
const dialog = (page: Page) => page.getByRole('dialog');
const change = async (page: Page): Promise<void> => {
	await page
		.getByRole('button', { name: /^Change/ })
		.first()
		.click();
};

test('a router keeps a location and a credential that no list has', async ({ page }) => {
	const bodies = sent(page, 'PUT', '/routers/301');
	await changes<Schema['Router']>(page, '/routers/301', (r) => {
		r.location_id = 9999;
		r.snmp_credential_id = 8888;
		r.interfaces_from = 'snmp';
	});
	await open(page, '/admin/routers/301');
	await change(page);
	const form = dialog(page);
	await expect(form.getByLabel('Location in the site')).toHaveValue('9999');
	await expect(form.getByLabel('Credential')).toHaveValue('8888');
	await form.getByLabel('Note').fill('Only the note');
	await form.getByRole('button', { name: 'Check' }).click();
	await expect(form.getByRole('button', { name: 'Save' })).toBeVisible();
	expect(bodies[0]?.body).toMatchObject({
		location_id: 9999,
		snmp_credential_id: 8888,
		note: 'Only the note'
	});
	// Another site has other locations.
	const site = form.getByLabel('Site', { exact: true });
	const other = await site
		.locator('option')
		.evaluateAll(
			(all, now) =>
				all.map((o) => (o as HTMLOptionElement).value).find((v) => v !== '' && v !== now),
			await site.inputValue()
		);
	await site.selectOption(other ?? '');
	await form.getByRole('button', { name: 'Check' }).click();
	await expect.poll(() => bodies.length).toBe(2);
	expect(bodies[1]?.body).toMatchObject({ location_id: null });
});

test('a location at a disabled site can get another name', async ({ page }) => {
	const bodies = sent(page, 'PUT', '/locations/7');
	await changes<Schema['LocationList']>(page, '/locations?*', (list) => {
		list.items = list.items
			.slice(0, 1)
			.map((l) => ({ ...l, id: 7, name: 'Room 9', site_id: 7777 }));
		list.total = 1;
	});
	await open(page, '/admin/places?show=locations');
	await page.getByRole('button', { name: 'Change Room 9' }).click();
	const form = dialog(page);
	await form.getByLabel('Name').fill('Room 10');
	await form.getByRole('button', { name: 'Check' }).click();
	await expect.poll(() => bodies[0]?.body).toMatchObject({ name: 'Room 10', site_id: 7777 });
});

test('the times of a published server stay to the second, and in the hour that comes twice', async ({
	page
}) => {
	const bodies = sent(page, 'PUT', '/published-servers/5');
	const times = { from: '2026-12-01T10:20:35Z', to: '2026-11-01T06:30:00Z' };
	await changes<Schema['PublishedServerList']>(page, '/published-servers?*', (list) => {
		list.items = list.items.slice(0, 1).map((s) => ({ ...s, ...times, id: 5, site_id: 7777 }));
		list.total = 1;
	});
	await open(page, '/published-servers');
	await change(page);
	const form = dialog(page);
	await form.getByLabel('Application').fill('Another name');
	await form.getByRole('button', { name: 'Check' }).click();
	await expect
		.poll(() => bodies[0]?.body)
		.toMatchObject({ ...times, name: 'Another name', site_id: 7777 });
	await form.getByLabel('Until').fill('2026-12-24T00:00');
	await form.getByRole('button', { name: 'Check' }).click();
	await expect
		.poll(() => bodies[1]?.body)
		.toMatchObject({ from: times.from, to: '2026-12-24T05:00:00.000Z' });
});

const sources = (page: Page, options: Record<string, unknown>) =>
	changes<Schema['SourceList']>(page, '/sources*', (list) => {
		list.items = list.items
			.slice(0, 1)
			.map((s) => ({ ...s, id: 4, kind: 'infoblox', name: 'Infoblox', options }));
		list.total = 1;
	});

test('a source keeps its options, whatever their form', async ({ page }) => {
	const options = { view: 'default', fields: { site: 'Site code' }, page: 1000, verify: false };
	const bodies = sent(page, 'PUT', '/sources/4');
	await sources(page, options);
	await open(page, '/admin/sources');
	await page.getByRole('button', { name: 'Change Infoblox' }).click();
	const form = dialog(page);
	await expect(form.getByLabel('Which attribute holds what')).toHaveValue('site=Site code');
	await accessible(page);
	await form.getByLabel('Name').fill('Infoblox 2');
	await form.getByRole('button', { name: 'Save' }).click();
	await expect(form).toHaveCount(0);
	expect(bodies[0]?.body).toMatchObject({ name: 'Infoblox 2' });
	expect((bodies[0]?.body as Schema['SourceInput']).options).toEqual(options);
});

test('an admin can say which attribute holds what, and which list a provider has', async ({
	page
}) => {
	const bodies = sent(page, 'POST', '/sources');
	await open(page, '/admin/sources');
	await page.getByRole('button', { name: 'Add a source' }).click();
	const form = dialog(page);
	await form.getByLabel('Name').fill('Infoblox');
	await form.getByLabel('Which attribute holds what').fill('site');
	await expect(form.getByText('Line 1 is not a field, = and an attribute.')).toBeVisible();
	await expect(form.getByRole('button', { name: 'Save' })).toBeDisabled();
	await form.getByLabel('Which attribute holds what').fill('site=Site code\ntag:vlan=VLAN');
	await form.getByRole('button', { name: 'Save' }).click();
	await expect(form).toHaveCount(0);
	await page.getByRole('button', { name: 'Add a source' }).click();
	await form.getByLabel('Kind').selectOption('provider');
	await form.getByLabel('Name').fill('AWS');
	await form.getByLabel('List').selectOption('aws');
	await form.getByRole('button', { name: 'Save' }).click();
	await expect(form).toHaveCount(0);
	expect(bodies.map((b) => (b.body as Schema['SourceInput']).options)).toEqual([
		{ fields: { site: 'Site code', 'tag:vlan': 'VLAN' } },
		{ list: 'aws' }
	]);
});

test('a key that is held or pressed twice checks, and saves nothing', async ({ page }) => {
	const all = sent(page, 'POST', '/sites');
	await open(page, '/admin/places');
	await page.getByRole('button', { name: 'Add a site' }).click();
	const form = dialog(page);
	await form.getByLabel('Code').fill('S99');
	await form.getByLabel('Name').fill('Example');
	await page.keyboard.down('Enter');
	await expect(form.getByRole('button', { name: 'Save' })).toBeVisible();
	// The key is still down: the browser sends it again and again.
	for (let i = 0; i < 5; i++) await page.keyboard.down('Enter');
	await page.keyboard.up('Enter');
	await page.keyboard.press('Enter');
	await expect(form.getByRole('button', { name: 'Save' })).toBeEnabled();
	expect(all.map((r) => r.dry)).toEqual([true]);
	await expect(form.getByRole('status')).toBeFocused();
	await form.getByRole('button', { name: 'Save' }).focus();
	await page.keyboard.press('Enter');
	await expect(form).toHaveCount(0);
	expect(all.map((r) => r.dry)).toEqual([true, false]);
});

test('one change of roles takes 1,000 interfaces, and the page says so', async ({ page }) => {
	const bodies = sent(page, 'POST', '/interfaces/roles');
	await changes<Schema['InterfaceList']>(page, '/interfaces?*', (list) => {
		const [one] = list.items;
		if (!one) return;
		list.items = Array.from({ length: 1500 }, (_, i) => ({
			...one,
			id: i + 1,
			role: 'not-set' as const,
			suggested_role: 'wan' as const
		}));
		list.total = 1500;
		delete list.next;
	});
	await open(page, '/admin/interfaces?role=not-set');
	await page.getByRole('button', { name: 'WAN, the first 1,000 of 1,500' }).click();
	await expect(page.getByText('1,000 chosen')).toBeVisible();
	await page.getByRole('row').nth(1200).getByRole('checkbox').check();
	await expect(page.getByText('One change takes 1,000 at most: choose fewer.')).toBeVisible();
	const give = page.getByRole('button', { name: 'Give a role' });
	await expect(give).toHaveAttribute('aria-disabled', 'true');
	await page.getByRole('row').nth(1200).getByRole('checkbox').uncheck();
	await give.click();
	await dialog(page).getByRole('button', { name: 'Check' }).click();
	await expect.poll(() => bodies.length).toBe(1);
	expect((bodies[0]?.body as Schema['RoleChange']).interfaces).toHaveLength(1000);
});

test('a filter of the entries stays when a window closes', async ({ page }) => {
	await open(page, '/admin/addresses?show=entries&add=192.0.2.0%2F24');
	await dialog(page).getByRole('button', { name: 'Cancel' }).click();
	const only = page.getByLabel('Only');
	await only.selectOption('1');
	await expect(page).toHaveURL(/overrule=1/);
	await page.goto(`${page.url()}&add=192.0.2.0%2F24`);
	await dialog(page).getByRole('button', { name: 'Cancel' }).click();
	await expect(page).not.toHaveURL(/add=/);
	await expect(only).toHaveValue('1');
});
