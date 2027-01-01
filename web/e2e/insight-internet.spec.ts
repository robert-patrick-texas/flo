/** Internet and cloud: what it asks, what a click does, and that no gap reads as nothing. */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { accessible, bodies, changes, noSidewaysScroll, open, panel } from './open.ts';

type Schema = components['schemas'];
const PAGE = '/insight/internet';

/** The mock API marks no circuit as one to the Internet. */
const lines = (page: Page, most = 2) =>
	changes<Schema['CircuitList']>(page, '/circuits?*', (json) => {
		json.items.slice(0, most).forEach((c) => (c.internet = true));
	});
async function ready(page: Page): Promise<void> {
	await expect(panel(page, 'Both sides of the firewall')).toContainText('Total');
	await expect(panel(page, 'Published servers across the firewall')).toContainText(
		'Partner portal'
	);
	await expect(panel(page, 'Sites that would gain from their own Internet exit')).toContainText(
		'S14'
	);
}

for (const [theme, width] of [
	['light', 1440],
	['dark', 1024],
	['military', 390]
] as const)
	test(`the page in ${theme} at ${width} points`, async ({ page }) => {
		await lines(page);
		await open(page, PAGE, { theme, width });
		await ready(page);
		await expect(page.getByRole('heading', { level: 1 })).toContainText(
			'of the traffic is with the Internet'
		);
		await expect(panel(page, 'Circuits to the Internet')).toContainText('S01 main');
		await accessible(page);
		await noSidewaysScroll(page);
	});

test('each question is about the Internet, and a click goes to all of them', async ({ page }) => {
	const queries = bodies<Schema['Query']>(page, '/query');
	const exits = bodies<Schema['Focus']>(page, '/internet/exits');
	await open(page, PAGE);
	await ready(page);
	const online = queries.filter((q) => q.selection?.some((t) => t.field === 'far.scope'));
	expect(new Set(online.map((q) => q.group_by?.join() ?? q.kind))).toEqual(
		new Set([
			'far.provider',
			'near.site,far.provider',
			'far.as',
			'total',
			'gateway',
			'near.site,gateway'
		])
	);
	const partners = online.find((q) => q.kind === 'total');
	expect(partners?.selection?.at(-1)).toMatchObject({ field: 'far.class', values: ['extranet'] });
	await expect(page.locator('.lead')).toContainText('Partners (extranet) are');
	const cell = panel(page, 'Each provider’s share by site').getByTitle(/^S02, AWS/);
	await cell.focus();
	await page.keyboard.press('Enter');
	await expect(page).toHaveURL(/far\.provider/);
	await expect(page.getByRole('heading', { level: 1 })).toContainText('S02');
	await expect
		.poll(() => exits.at(-1)?.selection?.map((t) => `${t.field}:${t.values.join()}`))
		.toEqual(['site:102']);
	await expect(panel(page, 'Sites that would gain from their own Internet exit')).toContainText(
		'Only the sites of the selection count here'
	);
});

test('a site has no outside view, and the page says why', async ({ page }) => {
	await changes<Schema['InsideOutside']>(page, '/internet/both-sides', (json) => {
		delete json.outside;
		json.no_outside = 'The firewall translates addresses.';
	});
	await open(page, `${PAGE}?is=site:101`);
	const sides = panel(page, 'Both sides of the firewall');
	await expect(sides).toContainText('The firewall translates addresses.');
	await expect(sides.getByRole('row', { name: /Microsoft 365/ })).toContainText('Mbps');
	await expect(sides.getByRole('columnheader', { name: 'In, inside' })).toBeVisible();
	await expect(sides.getByRole('columnheader', { name: /outside/ })).toHaveCount(0);
	await expect(sides).not.toContainText('in the others');
	await sides.getByRole('button', { name: 'Show everything' }).click();
	await expect(page).not.toHaveURL(/site/);
});

test('what nobody measured is no zero', async ({ page }) => {
	await changes<Schema['SiteExits']>(page, '/internet/exits', (json) => {
		const [first] = json.items;
		if (first) Object.assign(first, { measured: 0.62, internet_share: null });
	});
	await open(page, PAGE);
	await ready(page);
	const exits = panel(page, 'Sites that would gain from their own Internet exit');
	await expect(exits.getByRole('row', { name: /S14/ })).toContainText('not known');
	await expect(exits.getByRole('row', { name: 'Measured for 62% of the period.' })).toBeVisible();
	const server = panel(page, 'Published servers across the firewall').getByRole('row', {
		name: /File exchange/
	});
	await expect(server).toContainText('no data');
	await expect(server.getByRole('cell', { name: 'no data' })).not.toHaveCount(0);
	await expect(server).not.toContainText(' of ');
	await expect(server).toContainText('Not known');
});

test('published servers take only the site of the selection, and the panel says so', async ({
	page
}) => {
	const all = bodies<Schema['Focus']>(page, '/internet/servers');
	await open(page, `${PAGE}?is=site:201&is=app:104`);
	const servers = panel(page, 'Published servers across the firewall');
	await expect(servers).toContainText('Only the site and the address of the selection count here');
	expect(all.at(-1)?.selection).toMatchObject([{ field: 'site', values: ['201'] }]);
});

test('a range leads to its server, because it is no host', async ({ page }) => {
	const range = '2001:db8:d001:9::/64';
	await changes<Schema['ServersJoined']>(page, '/internet/servers', (json) => {
		const [first] = json.items;
		if (first)
			Object.assign(first.server, {
				public_address: range,
				server_address: range,
				server: { kind: 'server', id: '101', name: 'Payroll' }
			});
	});
	await open(page, PAGE);
	const servers = panel(page, 'Published servers across the firewall');
	await expect(servers.getByRole('link', { name: range })).toHaveAttribute(
		'href',
		/\/enterprise-servers\/101/
	);
	await expect(servers.getByRole('button', { name: range })).toHaveCount(0);
});

test('what the selection leaves out is no missing setting', async ({ page }) => {
	await changes<Schema['ServersJoined']>(page, '/internet/servers', (json) => {
		Object.assign(json, { items: [], total: 0 });
	});
	await changes<Schema['SiteExits']>(page, '/internet/exits', (json) => {
		for (const e of json.items) delete e.through;
		json.info.coverage.notes = ['The data center on the way is not known.'];
	});
	await open(page, `${PAGE}?is=site:201`);
	const servers = panel(page, 'Published servers across the firewall');
	await expect(servers).toContainText('No published server has this site or address.');
	await expect(servers).not.toContainText('No server was published');
	await expect(panel(page, 'Sites that would gain from their own Internet exit')).toContainText(
		'The data center on the way is not known.'
	);
	await open(page, PAGE);
	await expect(servers).toContainText(
		'No server was published in this period. Operators and admins add them under Definitions, Servers.'
	);
});

test('a circuit on the second page of the list is there', async ({ page }) => {
	await changes<Schema['CircuitList']>(page, '/circuits?*', (json, asked) => {
		if (asked.url().includes('cursor=second')) {
			json.items = json.items.slice(0, 1).map((c) => ({ ...c, internet: true }));
			delete json.next;
		} else Object.assign(json, { items: json.items.slice(1), next: 'second' });
	});
	await open(page, PAGE);
	await expect(panel(page, 'Circuits to the Internet')).toContainText('S01 main');
});

test('one part that fails leaves the others', async ({ page }) => {
	await open(page, PAGE, { scene: 'state=failed,only=getSiteExits' });
	const exits = panel(page, 'Sites that would gain from their own Internet exit');
	await expect(exits.getByRole('alert')).toContainText('The flow database does not answer.');
	await expect(exits.getByRole('button', { name: 'Try again' })).toBeVisible();
	await expect(panel(page, 'Published servers across the firewall')).toContainText(
		'Partner portal'
	);
	await expect(panel(page, 'Circuits to the Internet')).toContainText('No circuit is marked');
});

test('a sentence about a site has a line of its own, and an empty share is explained', async ({
	page
}) => {
	await changes<Schema['SiteExits']>(page, '/internet/exits', (json) => {
		const [one] = json.items;
		if (one)
			json.items = [
				{ ...one, own_line: 'part', measured: 0.8 },
				{ ...one, site: { ...one.site, id: '199', name: 'S99' }, own_line: 'none', measured: 1 }
			];
	});
	await changes<Schema['Answer']>(page, '/query', (a) => {
		if (a.columns.join() !== 'near.site,far.provider') return;
		const [r] = a.rows;
		const key = (...ids: string[]) => ids.map((id) => ({ id, name: `Name ${id}` }));
		if (r)
			a.rows = [key('101', '7'), key('101', '8'), key('102', '7')].map((k) => ({ ...r, key: k }));
		a.info.coverage = { status: 'incomplete', share: 0.999, lost: 0, notes: [], silent: [] };
		a.info.coverage.silent = ['199'].map((id) => ({
			router: { kind: 'router', id: '399', name: 's99-wan-r01' },
			site: { kind: 'site', id, name: 'S99' },
			from: '2026-12-26T07:08:00Z'
		}));
	});
	await open(page, PAGE, { width: 390 });
	const exits = panel(page, 'Sites that would gain from their own Internet exit');
	const note = exits.getByRole('cell', { name: /^Measured for 80% of the period/ });
	await expect(note).toContainText('The site has a line of its own');
	expect((await note.boundingBox())?.height).toBeLessThan(80);
	await expect(exits.locator('tr.note')).toHaveCount(1);
	await expect(panel(page, 'Each provider’s share by site')).toContainText('Empty: none seen');
});
