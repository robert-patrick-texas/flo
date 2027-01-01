/** The page of each kind of thing: a host, a server, an application, a router, an interface and a site. */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { accessible, bodies, changes, facts, noSidewaysScroll, open, panel } from './open.ts';

type Schema = components['schemas'];
const address = (page: Page): string => decodeURIComponent(page.url().replace(/^.*?:\d+/, ''));
const more = (page: Page) => page.getByRole('navigation', { name: 'More about it' });

const PAGES = [
	{ path: '/sites/101', says: 'Servers at other sites that it uses most', of: 'getSitePage' },
	{ path: '/hosts/192.0.2.77', says: 'What it serves', of: 'getHost' },
	{ path: '/servers/192.0.2.77', says: 'Who uses it, by site', of: 'getServer' },
	{ path: '/apps/104', says: 'Its servers', of: 'getApplicationPage' },
	{ path: '/routers/301', says: 'Its interfaces', of: 'getRouterPage' },
	{ path: '/interfaces/501', says: 'Five figures', of: 'getInterfacePage' }
];

for (const { path, says, of } of PAGES) {
	for (const [theme, width] of [
		['light', 1440],
		['darkcb', 390],
		['federal', 1920]
	] as const)
		test(`${path} in ${theme} at ${width}`, async ({ page }) => {
			await open(page, path, { theme, width });
			await expect(page.getByRole('heading', { level: 1 })).toContainText(/:/);
			await expect(panel(page, says)).toBeVisible();
			await expect(page.getByRole('status').filter({ hasText: 'Loading' })).toHaveCount(0);
			await noSidewaysScroll(page);
			await accessible(page);
		});

	test(`${path} says what is missing, what failed, and what is not for this role`, async ({
		page
	}) => {
		await open(page, path, { scene: `state=partial,only=${of}` });
		await expect(page.getByRole('status').filter({ hasText: 'covered' }).first()).toBeVisible();
		await accessible(page);
		await page.context().clearCookies();
		await open(page, path, { scene: `state=failed,only=${of}` });
		await expect(panel(page, says).getByRole('alert')).toContainText('does not answer');
		await expect(panel(page, says).getByRole('button', { name: 'Try again' })).toBeVisible();
		// What does not depend on it goes on.
		await expect(page.getByRole('slider', { name: /^Traffic by / }).first()).toBeVisible();
		await page.context().clearCookies();
		await open(page, path, { scene: `state=refused,only=${of}` });
		await expect(panel(page, says)).toContainText('can see this');
		await page.context().clearCookies();
		await open(page, path, { scene: `state=empty,only=${of}` });
		await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
		await expect(panel(page, says)).not.toContainText(/NaN|undefined|null/);
	});
}

test('no address of a host stands in the address of a page', async ({ page }) => {
	for (const kind of ['hosts', 'servers']) {
		await open(page, `/${kind}/192.0.2.77?t=1h`);
		await expect(page).toHaveURL(new RegExp(`/${kind}\\?own=\\w+&t=1h$`));
		await expect(page.getByRole('heading', { level: 1 })).toContainText(/192\.0\.2\.77|s01-ph-073/);
	}
	await more(page).getByRole('link', { name: 'Open as a host' }).click();
	await expect(page).toHaveURL(/\/hosts\?own=\w+&t=1h$/);
	await panel(page, 'Conversations').getByText('Show more').waitFor();
	expect(address(page)).not.toContain('192.0.2');
	await open(page, '/hosts');
	await expect(page.getByText('Type an address in the search box')).toBeVisible();
});

test('a thing stays in the selection of its page, and the rest narrows it', async ({ page }) => {
	const asked: Schema['Focus'][] = [];
	page.on('request', (r) => {
		if (r.url().endsWith('/sites/101/page')) asked.push(r.postDataJSON() as Schema['Focus']);
	});
	await open(page, '/sites/101?t=1h&is=app:106');
	await expect(page).toHaveURL(/is=site%3A101&is=app%3A106&t=1h$/);
	await expect
		.poll(() => asked.at(-1)?.selection)
		.toEqual([
			{ field: 'site', op: 'is', values: ['101'] },
			{ field: 'app', op: 'is', values: ['106'] }
		]);
	await page.getByRole('button', { name: 'Clear all' }).click();
	await expect(page).toHaveURL(/\/sites\/101\?is=site%3A101&t=1h$/);
	await more(page).getByRole('link', { name: 'Open in Explore' }).click();
	await expect(page).toHaveURL(/\/explore\?is=site%3A101&t=1h$/);
	await open(page, '/sites/nothing');
	await expect(page.getByRole('heading', { level: 1 })).toHaveText('There is no such page');
});

test('a server says what an outage would stop: what others did with it, and what it began', async ({
	page
}) => {
	const needs = (more: boolean, bytes: number | null) =>
		changes<Schema['ServerPage']>(page, '/servers/192.0.2.77', (a) => {
			const [need] = a.needs;
			a.bytes = bytes;
			a.needs = need
				? [2e11, 3e10].map((n) => ({
						...need,
						server: { ...need.server, address: `192.0.2.${n / 1e10}` },
						bytes: n
					}))
				: [];
			a.more_needs = more;
		});
	const lead = page.locator('.lead');
	await needs(false, 9.23e8);
	await open(page, '/servers/192.0.2.77');
	await expect(lead).toContainText(
		'what they did with it: 923 MB in this period, and what it began itself: 230 GB.'
	);
	await needs(true, 0);
	await page.reload();
	await expect(lead).toContainText('would stop what it began itself: at least 230 GB in this');
});

test('a server says who uses it, and each name leads on', async ({ page }) => {
	await changes<Schema['ServerPage']>(page, '/servers/192.0.2.77', (a) => {
		const [site] = a.sites;
		if (!site) return;
		a.sites = [3, 9, 1].map((clients, i) => ({
			...site,
			site: { kind: 'site', id: String(101 + i), name: `S0${1 + i}` },
			clients
		}));
		a.outage = 'At least 13 hosts at 3 sites used it in this period.';
		a.more_services = true;
	});
	await open(page, '/servers/192.0.2.77?t=1h');
	await expect(page.getByRole('heading', { level: 1 })).toContainText('At least 13 hosts');
	const sites = panel(page, 'Who uses it, by site');
	await expect(sites).toContainText(/S02\s*9[\s\S]*S01\s*3[\s\S]*S03\s*1/);
	await expect(panel(page, 'What it offers')).toContainText('There are more.');
	await expect(panel(page, 'What it needs to work')).toContainText('Nobody knows who started 2');
	await sites.getByRole('button', { name: 'Table: Who uses it, by site' }).click();
	await expect(sites.getByRole('link', { name: 'S02' })).toHaveAttribute(
		'href',
		/\/sites\/102\?is=site%3A102&t=1h$/
	);
	await panel(page, 'What it offers').getByRole('button', { name: 'tcp/443' }).click();
	await expect(page).toHaveURL(/is=service%3Atcp%2F443|is=service%3Atcp%252F443/);
	await panel(page, 'What it needs to work').getByRole('button', { name: 's01-ws-025' }).click();
	await expect(page).toHaveURL(/\/servers\?own=\w+&t=1h$/);
});

test('an interface shows its counters beside the flows, and a gap stays one', async ({ page }) => {
	const bodies: Schema['Focus'][] = [];
	page.on('request', (r) => {
		if (r.url().endsWith('/interfaces/501/page')) bodies.push(r.postDataJSON() as Schema['Focus']);
	});
	await changes<Schema['InterfacePage']>(page, '/interfaces/501/page', (a) => {
		a.start = '2026-12-26T14:00:00Z';
		a.step = 21_600;
		// The clocks changed in the third step.
		a.starts = [0, 6, 12, 19, 25].map((h) =>
			new Date(Date.parse(a.start) + h * 3_600_000).toISOString()
		);
		a.counter_share = 0.8;
		a.counter_in = [5e8, 6e8, null, 7e8, 6e8];
		a.counter_out = [1e8, 1e8, 1e8, 2e8, 1e8];
		a.flow_in = [4.9e8, 5.8e8, null, null, 5.9e8];
		a.flow_out = [9e7, 9e7, 9e7, 1.9e8, 9e7];
		a.out.explained = null;
	});
	await open(page, '/interfaces/501?t=1h&is=app:106');
	const five = panel(page, 'Five figures');
	await expect(five.getByRole('region', { name: 'In', exact: true })).toContainText(
		/Rate of the circuit\s*1\.00 Gbps\s*Speed of the port\s*10\.0 Gbps\s*Measured\s*512 Mbps[\s\S]*97%[\s\S]*620 Mbps/
	);
	await expect(five.getByRole('region', { name: 'Out', exact: true })).toContainText('not known');
	await expect(five).toContainText('All of the interface, and not only what is chosen');
	expect(bodies.at(-1)).toEqual({ time: { last: '1h' } });
	const both = panel(page, 'Counters and flows');
	const up = both.getByRole('slider', { name: '↑ In' });
	await expect(up.locator('path.line')).toHaveCount(4); // two stretches of each line
	await up.focus();
	await page.keyboard.press('Home');
	await expect(up).toHaveAttribute('aria-valuetext', /counted 500 Mbps, by flows 490 Mbps/);
	await page.keyboard.press('ArrowRight');
	await page.keyboard.press('ArrowRight');
	await page.keyboard.press('ArrowRight');
	await expect(up).toHaveAttribute(
		'aria-valuetext',
		/Dec 27, 04:00.*counted 700 Mbps, by flows no data/
	);
	await expect(five).toContainText('mean, by its counters, for 80% of the time');
});

test('without counters the page says so, and shows no 0 for them', async ({ page }) => {
	await changes<Schema['InterfacePage']>(page, '/interfaces/501/page', (a) => {
		for (const f of [a.in, a.out]) Object.assign(f, { measured: null, explained: null });
		Object.assign(a, { counter_in: [], counter_out: [], errors: null, drops: null });
		a.from_counters = false;
	});
	await open(page, '/interfaces/501');
	const five = panel(page, 'Five figures');
	await expect(five).toContainText(/Measured\s*not known/);
	await expect(five).toContainText('Nobody reads its counters of errors and lost packets');
	await expect(five).toContainText('The 95th percentile is from the flows');
	await expect(panel(page, 'What the flows say')).toBeVisible();
});

test('the page of one address names the others of its host, and shows all of them in Explore', async ({
	page
}) => {
	const asked = bodies<Schema['Query']>(page, '/query');
	await facts(page, '/explain/address/*', { also: ['2001:db8:c:1::12'] });
	await open(page, '/hosts/192.0.2.77?t=1h');
	const lead = page.locator('.lead');
	await expect(lead).toContainText(
		'The same name has 2001:db8:c:1::12 too. This page shows 192.0.2.77 alone.'
	);
	await lead.getByRole('link', { name: 'Show both in Explore' }).click();
	await expect(page).toHaveURL(/\/explore\?own=\w+&t=1h$/);
	await expect
		.poll(() => asked.map((q) => q.selection?.[0]?.values?.join(' ')))
		.toContain('192.0.2.77 2001:db8:c:1::12');
	await expect(page.getByText('This page shows')).toHaveCount(0);
});

test('nothing is new where flo has nothing older', async ({ page }) => {
	const first = panel(page, 'Networks it contacts for the first time');
	await changes<Schema['HostPage']>(page, '/hosts/192.0.2.77', (a) => {
		a.new = [{ kind: 'as', id: '64500', name: 'Example Cloud', detail: 'AS64500' }];
	});
	await open(page, '/hosts/192.0.2.77?t=1h');
	await expect(first).toContainText(/New in this period\. flo looked back to .*flo saw 62%/);
	await first.getByRole('button', { name: 'Example Cloud' }).click();
	await expect(page).toHaveURL(/is=far\.as%3A64500/);
	await page.unrouteAll({ behavior: 'wait' });
	await changes<Schema['HostPage']>(page, '/hosts/192.0.2.77', (a) => {
		a.new = [];
		delete a.new_since;
		a.new_note = 'What is new is not known now: The answer would read too many flows.';
	});
	await open(page, '/hosts/192.0.2.77?t=1h');
	await expect(first).toHaveText(/What is new is not known now: The answer would read too many/);
	await page.unrouteAll({ behavior: 'wait' });
	await changes<Schema['HostPage']>(page, '/hosts/192.0.2.77', (a) => {
		a.new = [];
		delete a.new_since;
		delete a.new_note;
	});
	await open(page, '/hosts/192.0.2.77?t=1h');
	await expect(first).toContainText('nobody knows what is new. Choose a shorter period');
});

test('a router says what happened to it, also twice in one second', async ({ page }) => {
	await changes<Schema['RouterPage']>(page, '/routers/301/page', (a) => {
		Object.assign(a.router.health, { state: 'silent', lost: 0, records_per_second: 0 });
		const [event] = a.events;
		if (!event) throw new Error('the mock has no event');
		// One for each part of the router.
		a.events = [
			{ ...event, kind: 'restarted' },
			{ ...event, kind: 'restarted' }
		];
		a.more_events = true;
	});
	await open(page, '/routers/301');
	const events = panel(page, 'What happened to it');
	await expect(events.getByRole('cell', { name: 'Restarted', exact: true })).toHaveCount(2);
	await expect(events).toContainText('These are the newest 2.');
	await expect(page.locator('.tiles')).toContainText(/Lost in the past hour\s*Not known/);
});

test('a service with port 0 is chosen as the search box takes it', async ({ page }) => {
	await changes<Schema['HostPage']>(page, '/hosts/192.0.2.77', (a) => {
		const [use] = a.serves;
		if (use) a.serves = [{ ...use, protocol: 17, port: 0 }];
	});
	await open(page, '/hosts/192.0.2.77?t=1h');
	const asked = page.waitForRequest(
		(r) =>
			r.url().includes('/hosts/') &&
			!!(r.postDataJSON() as Schema['Focus']).selection?.some((t) => t.field === 'service')
	);
	await panel(page, 'What it serves').getByRole('button', { name: 'udp/0' }).click();
	expect(((await asked).postDataJSON() as Schema['Focus']).selection).toContainEqual({
		field: 'service',
		op: 'is',
		values: ['udp/0']
	});
});

test('one more site is no "1 more sites"', async ({ page }) => {
	await changes<Schema['EnterpriseServerPage']>(page, '/enterprise-servers/*/page', (a) => {
		const site = (i: number) => ({ kind: 'site', id: String(101 + i), name: `S${11 + i}` });
		const [[entry], [used]] = [a.server.entries, a.sites];
		if (!entry || !used) return;
		a.server.entries = Array.from({ length: 4 }, (_, i) => ({ ...entry, site: site(i) }));
		a.sites = Array.from({ length: 15 }, (_, i) => ({ ...used, site: site(i) }));
	});
	await open(page, '/enterprise-servers/101');
	await expect(page.getByText('1 more site', { exact: true })).toBeVisible();
	await expect(panel(page, 'Who uses it, by site')).toContainText('1 more site. The table');
});
