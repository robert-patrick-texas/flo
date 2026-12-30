/** Published servers: what each role sees and may do, the ways from a server to its page and its traffic, and protocols without ports. */
import { expect, test, type Locator, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { sent } from './admin.ts';
import { accessible, bodies, changes, noSidewaysScroll, open } from './open.ts';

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
		await open(page, '/published-servers');
		await page.getByRole('button', { name, exact: true }).click();
		await expect(page).toHaveURL(/\/servers\?/);
		await expect(page.locator('main')).toContainText(address);
		expect(decodeURIComponent(page.url())).not.toContain(address);
		await expect.poll(() => asked).toContain(`/api/v1/servers/${address}`);
		await page.goBack();
		await expect(page).toHaveURL(/\/published-servers$/);
	}
});

for (const { theme, width } of [
	{ theme: 'light', width: 390 },
	{ theme: 'light', width: 768 },
	{ theme: 'dark', width: 1440 },
	{ theme: 'darkcb', width: 1440 },
	{ theme: 'federal', width: 390 }
])
	test(`the page in ${theme} at ${width}`, async ({ page }) => {
		await open(page, '/published-servers', { theme, width });
		await expect(page.getByRole('heading', { level: 1 })).toHaveText('Published servers');
		await expect(page).toHaveTitle('Published servers · flo');
		await expect(rows(page).nth(1)).toContainText('TCP');
		await noSidewaysScroll(page);
		await accessible(page);
	});

test('the page says when it failed, and tries again', async ({ page, context }) => {
	await open(page, '/published-servers', { scene: 'state=failed,only=listPublishedServers' });
	await expect(page.getByRole('alert').first()).toContainText('The flow database does not answer.');
	await context.clearCookies();
	await page.getByRole('button', { name: 'Try again' }).first().click();
	await expect(rows(page).nth(1)).toContainText('TCP');
});

for (const [role, changes, deletes, nothing] of [
	['read-only', false, false, 'No published server yet.'],
	['operator', true, false, 'No published server yet. Add one.'],
	['admin', true, true, 'No published server yet. Add one, or import a file.']
] as const)
	test(`${role} sees the list, and only the buttons of the role`, async ({ page, context }) => {
		const asked: string[] = [];
		page.on('request', (r) => asked.push(new URL(r.url()).pathname));
		// The address of before leads here, whoever opens it, and keeps the selection.
		await open(page, '/admin/servers?is=site:114', { scene: `role=${role}` });
		await expect(page).toHaveURL(/\/published-servers\?is=site(:|%3A)114$/);
		await expect(rows(page)).toHaveCount(2);
		const menu = page.getByRole('navigation', { name: 'Pages' });
		await menu.getByRole('button', { name: 'Definitions' }).click();
		await expect(menu.getByRole('link', { name: 'Published servers' })).toHaveAttribute(
			'aria-current',
			'page'
		);
		await page.keyboard.press('Escape');
		const main = page.locator('main');
		await expect(main.getByRole('button', { name: /^Show traffic/ })).toHaveCount(1);
		for (const [name, may] of [
			['Add a server', changes],
			[/^Change/, changes],
			[/^Delete/, deletes]
		] as const)
			await expect(main.getByRole('button', { name })).toHaveCount(may ? 1 : 0);
		await expect(main.getByRole('link')).toHaveText(deletes ? ['Import a file'] : []);
		await expect(main.getByRole('columnheader', { name: 'Do' })).toHaveCount(changes ? 1 : 0);
		await accessible(page);
		if (changes) {
			await main.getByRole('button', { name: /^Change/ }).click();
			await expect(dialog(page).getByLabel('Until')).toHaveAccessibleDescription(
				'To end a server, set this time.'
			);
			await expect(dialog(page).getByLabel('Site').locator('option').nth(1)).toBeAttached();
			await accessible(page);
		}
		expect(asked.filter((p) => /\/api\/v1\/(accounts|audit|imports|jobs|sources)/.test(p))).toEqual(
			[]
		);
		await context.clearCookies();
		await open(page, '/published-servers', { scene: `role=${role},state=empty` });
		await expect(main.getByText(nothing, { exact: true })).toBeVisible();
	});

test('a row leads to the traffic of its server, and the list keeps no key before that', async ({
	page
}) => {
	const questions = bodies<Schema['Query']>(page, '/query');
	await servers(page, [
		{ server_address: '192.0.2.77', server_port: 8443, protocol: 6 },
		{ server_address: '2001:db8::5', server_port: 0, public_port: 0, protocol: 17 }
	]);
	for (const [name, terms] of [
		[
			'Server 1',
			[
				{ field: 'protocol', op: 'is', values: ['6'] },
				{ field: 'near.port', op: 'is', values: ['8443'] },
				{ field: 'near.host', op: 'is', values: ['192.0.2.77'] }
			]
		],
		[
			'Server 2',
			[
				{ field: 'protocol', op: 'is', values: ['17'] },
				{ field: 'near.host', op: 'is', values: ['2001:db8::5'] }
			]
		]
	] as const) {
		await open(page, '/published-servers?t=24h');
		await expect(rows(page)).toHaveCount(3);
		const kept = () => page.evaluate(() => sessionStorage.getItem('flo.own')?.split('"is"').length);
		const before = await kept();
		if (name === 'Server 1') expect(before).toBeUndefined();
		questions.length = 0;
		await page.getByRole('button', { name: `Show traffic of ${name}` }).click();
		await expect(page).toHaveURL(/\/explore\?.*own=.*t=24h$/);
		expect(decodeURIComponent(page.url())).not.toContain(terms.at(-1)?.values[0]);
		await expect.poll(() => questions.length).toBeGreaterThan(0);
		expect(questions[0]?.selection).toEqual(terms);
		await expect(page.locator('main h1')).toBeVisible();
	}
});

test('a server that ends says when, and Delete names that way', async ({ page }) => {
	await servers(page, [{ to: '2026-12-24T05:00:00Z' }]);
	await open(page, '/published-servers');
	await expect(rows(page).nth(1)).toContainText('Until Thu, Dec 24, 00:00');
	await page.getByRole('button', { name: 'Delete Server 1' }).click();
	await expect(dialog(page)).toContainText('give it an end instead');
	await expect(dialog(page)).not.toContainText('disable');
});

test('the address of a server is there on a phone too', async ({ page }) => {
	await servers(page, [
		{
			name: 'Partner portal of the north',
			public_address: '2001:db8:1234:5678:9abc:def0:1234:5678',
			server_address: '2001:db8:4321:8765:cba9:0fed:4321:8765'
		}
	]);
	await open(page, '/published-servers', { width: 390 });
	for (const name of [/^\[2001:db8:4321/, /^Traffic/, /^Delete/]) {
		const button = page.getByRole('button', { name });
		await button.scrollIntoViewIfNeeded();
		await expect(button).toBeInViewport({ ratio: 1 });
	}
	// The list itself does not scroll sideways: nothing of a row is out of sight.
	const list = page.getByRole('region', { name: 'Published servers' }).last();
	expect(await list.evaluate((e) => e.scrollWidth - e.clientWidth)).toBeLessThanOrEqual(0);
	await noSidewaysScroll(page);
});

/** How many lines the address in a text takes, without its port. */
const linesOf = (of: Locator) =>
	of.evaluate((e) => {
		const text = [...e.childNodes].find((n) => n.nodeType === 3 && n.nodeValue?.trim());
		const address = /\S+/.exec(text?.nodeValue ?? '');
		if (!text || !address) return 0;
		const range = document.createRange();
		range.setStart(text, address.index);
		range.setEnd(text, address.index + address[0].length);
		return new Set([...range.getClientRects()].map((r) => Math.round(r.y))).size;
	});

test('no width breaks an IPv4 address, and an IPv6 address takes few lines', async ({ page }) => {
	const site = { kind: 'site', id: '101', name: 'S01 Example City North' };
	const more = { site, source: 'palo-alto', from: '2025-11-26T14:00:00Z' };
	await servers(page, [
		{ ...more, public_address: '198.51.100.200', server_address: '198.18.200.200' },
		{
			...more,
			name: 'The partner portal of the north',
			public_address: '2001:db8:1234:5678:9abc:def0:1234:5678',
			server_address: '2001:db8:4321:8765:cba9:0fed:4321:8765'
		}
	]);
	for (const width of [360, 390, 761, 900, 1100, 1440]) {
		await open(page, '/published-servers', { width });
		const inside = page.getByTitle('Open its page in Insight').filter({ visible: true });
		await expect(inside).toHaveCount(2);
		const publics = page.locator('.ends');
		for (const [i, most] of [1, 3].entries())
			for (const end of [publics.nth(i), inside.nth(i)])
				expect(await linesOf(end), `row ${i + 1} at ${width}`).toBeLessThanOrEqual(most);
		if (width > 760) continue;
		const list = page.getByRole('region', { name: 'Published servers' }).last();
		const out = await list.evaluate((e) => e.scrollWidth - e.clientWidth);
		expect(out, `out of sight at ${width}`).toBeLessThanOrEqual(0);
	}
});

test('ICMP has no ports: the form shows none, and sends 0 for both', async ({ page }) => {
	const bodies = sent(page, 'POST', '/published-servers');
	await open(page, '/published-servers');
	await page.getByRole('button', { name: 'Add a server' }).click();
	const form = dialog(page);
	await form.getByLabel('Application').fill('Answers to ping');
	await form.getByLabel('Public port').fill('8080');
	const protocol = form.getByLabel('Protocol');
	await expect(protocol).toHaveValue('6');
	const [four, six] = [
		['198.51.100.80', '192.0.2.77'],
		['2001:db8::80', '2001:db8::5']
	] as const;
	for (const [i, [name, number, ports, [outside, inside]]] of (
		[
			['ICMP (IPv4)', 1, false, four],
			['ICMPv6 (IPv6)', 58, false, six],
			['ESP', 50, false, four],
			['UDP', 17, true, four],
			['SCTP', 132, true, six]
		] as const
	).entries()) {
		await form.getByLabel('Public address').fill(outside);
		await form.getByLabel('Server address, inside').fill(inside);
		await protocol.selectOption({ label: name });
		await expect(form.getByLabel(/port$/)).toHaveCount(ports ? 2 : 0);
		await form.getByRole('button', { name: 'Check' }).click();
		await expect.poll(() => bodies.length).toBe(i + 1);
		expect(bodies[i]?.body).toMatchObject({
			protocol: number,
			public_address: outside,
			server_address: inside,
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
		{ ...none, protocol: 6, server_address: '192.0.2.79' },
		{ ...none, protocol: 253, server_address: '192.0.2.80' }
	]);
	await open(page, '/published-servers');
	await expect(rows(page).nth(1)).toContainText(/198\.51\.100\.80\s+ICMP/);
	await expect(rows(page).nth(2)).toContainText(/198\.51\.100\.80\s+GRE/);
	await expect(rows(page).nth(3)).toContainText(/198\.51\.100\.80 all ports\s+TCP/);
	await expect(rows(page).nth(4)).toContainText(/198\.51\.100\.80\s+protocol 253/);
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
