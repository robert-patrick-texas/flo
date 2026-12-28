/** Published servers and published settings: the way to a server in Insight, protocols without ports, and where Go back ends. */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { changes, sent } from './admin.ts';
import { accessible, noSidewaysScroll, open } from './open.ts';

type Schema = components['schemas'];
const dialog = (page: Page) => page.getByRole('dialog');
const rows = (page: Page) =>
	page.getByRole('region', { name: 'Published servers' }).getByRole('row');
/** The mock has one server. These stand in its place. */
const servers = (page: Page, all: Partial<Schema['PublishedServer']>[]) =>
	changes<Schema['PublishedServerList']>(page, '/published-servers?*', (list) => {
		const [one] = list.items;
		if (one) list.items = all.map((s, i) => ({ ...one, id: i + 1, name: `Server ${i + 1}`, ...s }));
		list.total = all.length;
	});

test('the inside address opens One server, and stands in no address of a page', async ({
	page
}) => {
	await servers(page, [
		{ server_address: '192.0.2.77', server_port: 8443 },
		{ public_address: '2001:db8::80', server_address: '2001:db8::5', server_port: 443 }
	]);
	for (const [name, address] of [
		['192.0.2.77 8443', '192.0.2.77'],
		['[2001:db8::5] 443', '2001:db8::5']
	] as const) {
		const asked: string[] = [];
		page.on('request', (r) => asked.push(decodeURIComponent(new URL(r.url()).pathname)));
		await open(page, '/admin/servers');
		await page.getByRole('button', { name, exact: true }).click();
		await expect(page).toHaveURL(/\/servers\?/);
		await expect(page.locator('main')).toContainText(address);
		expect(decodeURIComponent(page.url())).not.toContain(address);
		await expect.poll(() => asked).toContain(`/api/v1/servers/${address}`);
		await page.goBack();
		await expect(page).toHaveURL(/\/admin\/servers$/);
	}
});

test('the address of a server is there on a phone too', async ({ page }) => {
	await servers(page, [
		{
			name: 'Partner portal of the north',
			public_address: '2001:db8:1234:5678:9abc:def0:1234:5678',
			server_address: '2001:db8:4321:8765:cba9:0fed:4321:8765'
		}
	]);
	await open(page, '/admin/servers', { width: 390 });
	for (const name of [/^\[2001:db8:4321/, /^Delete/]) {
		const button = page.getByRole('button', { name });
		await button.scrollIntoViewIfNeeded();
		await expect(button).toBeInViewport({ ratio: 1 });
	}
	// The list itself does not scroll sideways: nothing of a row is out of sight.
	const list = page.getByRole('region', { name: 'Published servers' }).last();
	expect(await list.evaluate((e) => e.scrollWidth - e.clientWidth)).toBeLessThanOrEqual(0);
	await noSidewaysScroll(page);
});

test('ICMP has no ports: the form shows none, and sends 0 for both', async ({ page }) => {
	const bodies = sent(page, 'POST', '/published-servers');
	await open(page, '/admin/servers');
	await page.getByRole('button', { name: 'Add a server' }).click();
	const form = dialog(page);
	await form.getByLabel('Application').fill('Answers to ping');
	await form.getByLabel('Public address').fill('198.51.100.80');
	await form.getByLabel('Server address, inside').fill('192.0.2.77');
	await form.getByLabel('Public port').fill('8080');
	const protocol = form.getByLabel('Protocol');
	await expect(protocol).toHaveValue('6');
	for (const [i, [name, number, ports]] of (
		[
			['ICMP', 1, false],
			['ICMPv6', 58, false],
			['ESP', 50, false],
			['UDP', 17, true],
			['SCTP', 132, true]
		] as const
	).entries()) {
		await protocol.selectOption({ label: name });
		await expect(form.getByLabel(/port$/)).toHaveCount(ports ? 2 : 0);
		await form.getByRole('button', { name: 'Check' }).click();
		await expect.poll(() => bodies.length).toBe(i + 1);
		expect(bodies[i]?.body).toMatchObject({
			protocol: number,
			public_port: ports ? 8080 : 0,
			server_port: ports ? 443 : 0
		});
	}
	await accessible(page);
});

test('a server without ports says none, in the list and in the form', async ({ page }) => {
	const bodies = sent(page, 'PUT', '/published-servers/1');
	const none = { public_address: '198.51.100.80', public_port: 0, server_port: 0 };
	await servers(page, [
		{ ...none, protocol: 1, server_address: '192.0.2.77' },
		{ ...none, protocol: 47, server_address: '192.0.2.78' },
		{ ...none, protocol: 6, server_address: '192.0.2.79' }
	]);
	await open(page, '/admin/servers');
	await expect(rows(page).nth(1)).toContainText(/198\.51\.100\.80\s+ICMP/);
	await expect(rows(page).nth(2)).toContainText(/198\.51\.100\.80\s+protocol 47/);
	await expect(rows(page).nth(3)).toContainText(/198\.51\.100\.80 all ports\s+TCP/);
	await expect(page.getByRole('button', { name: '192.0.2.77', exact: true })).toBeVisible();
	await expect(
		page.getByRole('button', { name: '192.0.2.79 all ports', exact: true })
	).toBeVisible();
	await page.getByRole('button', { name: 'Change Server 1' }).click();
	const form = dialog(page);
	await expect(form.getByLabel('Protocol')).toHaveValue('1');
	await expect(form.getByLabel(/port$/)).toHaveCount(0);
	await form.getByLabel('Application').fill('Another name');
	await form.getByRole('button', { name: 'Check' }).click();
	await expect
		.poll(() => bodies[0]?.body)
		.toMatchObject({ protocol: 1, public_port: 0, server_port: 0, name: 'Another name' });
});

const versions = (page: Page, whole: number, all: number) =>
	changes<Schema['SettingsVersionList']>(page, '/settings-versions?*', (list) => {
		const [one] = list.items;
		if (one)
			list.items = Array.from({ length: all }, (_, i) => ({
				...one,
				version: all - i,
				can_restore: i < whole,
				loaded: i === 0
			}));
		list.total = all;
	});

test('the list of versions says how far Go back works, and where it ends', async ({ page }) => {
	await versions(page, 50, 53);
	await open(page, '/admin/settings');
	const list = page.getByRole('region', { name: 'Published settings' }).last();
	await expect(page.getByText('"Go back" works for the newest 50.')).toBeVisible();
	const end = list.getByRole('row').filter({ hasText: '"Go back" ends here.' });
	await expect(end).toHaveCount(1);
	// Version 53 is in use, 4 is the last of the 50, and the mark stands between 4 and 3.
	await expect(list.getByRole('button', { name: /^Go back/ })).toHaveCount(49);
	const text = await list.getByRole('row').allInnerTexts();
	const mark = text.findIndex((t) => t.includes('ends here'));
	expect(text[mark - 1]).toMatch(/^4\s/);
	expect(text[mark - 1]).toContain('Go back');
	expect(text[mark + 1]).toMatch(/^3\s/);
	expect(text.slice(mark + 1).join()).not.toContain('Go back');
	await accessible(page);
});

test('no end is marked while every version can come back', async ({ page }) => {
	await versions(page, 50, 12);
	await open(page, '/admin/settings');
	await expect(page.getByRole('button', { name: /^Go back/ })).toHaveCount(11);
	await expect(page.getByText('ends here')).toHaveCount(0);
});
