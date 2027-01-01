/** VPN and partners: outside beside inside, what flo says of each connection, its tunnels over time, and the form of an admin. */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { sent } from './admin.ts';
import {
	accessible,
	block,
	changes,
	headline,
	noSidewaysScroll,
	open,
	quiet,
	says
} from './open.ts';

type Schema = components['schemas'];
const PAGE = '/insight/tunnels';
const list = (page: Page) => block(page, 'VPN and partners');
const row = (page: Page, name: string) => list(page).locator('tbody tr', { hasText: name });
const dialog = (page: Page) => page.getByRole('dialog');
const part = (page: Page, n: number) => dialog(page).getByRole('group', { name: `Tunnel ${n}` });

for (const [theme, width] of [
	['light', 390],
	['dark', 390],
	['light', 1440],
	['dark', 1440],
	['federal', 1440]
] as const)
	test(`the page and its form in ${theme} at ${width}`, async ({ page }) => {
		await open(page, `${PAGE}?connection=105`, { theme, width, scene: 'role=admin' });
		await expect(block(page, 'Example partner over time')).toContainText('Outside: Backup, DC2');
		await quiet(page);
		await noSidewaysScroll(page);
		await accessible(page);
		await row(page, 'Example partner').getByRole('button', { name: 'Change' }).click();
		await expect(part(page, 2).getByLabel('Outside, here')).toHaveValue('203.0.113.108');
		expect(await dialog(page).evaluate((e) => e.scrollWidth - e.clientWidth)).toBeLessThanOrEqual(
			0
		);
		await accessible(page);
	});

test('each connection says whether it fits, and what is not known is no number', async ({
	page
}) => {
	await open(page, PAGE, { scene: 'role=read-only' });
	await expect(headline(page)).toHaveText('4 of 5 connections need a look');
	await expect(page.locator('.lead')).toContainText('Never add the two');
	const names = list(page).locator('tbody .name button');
	await expect(names).toHaveText([
		'VPN West',
		'VPN South',
		'VPN East',
		'Cloud access',
		'Example partner'
	]);
	await expect(row(page, 'VPN East')).toContainText(
		/203\.0\.113\.90.*anybody.*198\.18\.200\.0\/21.*412 Mbps.*381 Mbps.*They fit.*Outside \S+ TB\. Good: \S+ TB to \S+ TB\. The tunnel adds 71 bytes to a packet.*1,204/s
	);
	await expect(row(page, 'VPN West')).toContainText(/They do not fit.*47% is missing outside/s);
	const south = row(page, 'VPN South');
	await expect(south).toContainText(
		/not known.*52\.0 Mbps.*Outside not known.*Type the other end/s
	);
	await expect(south.locator('.track i')).toHaveCount(1);
	await expect(row(page, 'Cloud access')).toContainText(
		/DC1, DC2 and 1 more.*Other end: Cloudflare.*DC1\s*61%.*DC2\s*27%.*Also comes in at DC4/s
	);
	await expect(row(page, 'Example partner')).toContainText(
		/Main, DC1\s*0%\s*last.*Backup, DC2\s*100%.*It hides the people.*The backup carries the traffic, since Dec 26, 02:14/s
	);
	// A reader sees all of it, and changes nothing.
	await expect(page.getByRole('button', { name: /Add a connection|Change|Delete/ })).toHaveCount(0);
});

test('a click shows the tunnels over time and what the connection is used for, and a second one closes it', async ({
	page
}) => {
	const asked: Schema['Query'][] = [];
	page.on('request', (r) => {
		const body = r.url().endsWith('/query') ? (r.postDataJSON() as Schema['Query']) : null;
		if (body?.group_by?.[0] === 'app' && body.selection?.length) asked.push(body);
	});
	await open(page, PAGE);
	await row(page, 'Cloud access')
		.getByRole('button', { name: 'Cloud access', exact: true })
		.click();
	const over = block(page, 'Cloud access over time');
	await expect(over.locator('li')).toHaveText([
		'Inside',
		'Outside: DC1',
		'Outside: DC2',
		'Outside: DC4'
	]);
	const colors = await over
		.locator('path[style]')
		.evaluateAll((all) => all.map((p) => getComputedStyle(p).stroke));
	expect(new Set(colors).size).toBe(4);
	await over.getByRole('slider').press('ArrowLeft');
	await expect(over.getByRole('slider')).toHaveAttribute(
		'aria-valuetext',
		/Inside .*bps, Outside: DC1 .*bps, Outside: DC2/
	);
	await over.getByRole('button', { name: 'Out', exact: true }).click();
	await expect(over.getByRole('button', { name: 'Out', exact: true })).toHaveAttribute(
		'aria-pressed',
		'true'
	);
	await expect(
		block(page, 'What Cloud access is used for').locator('li, tr').first()
	).toBeVisible();
	expect(asked.at(-1)?.selection).toEqual([
		{ field: 'near.site', values: [expect.stringMatching(/^\d+$/)] }
	]);
	await row(page, 'Cloud access')
		.getByRole('button', { name: 'Cloud access', exact: true })
		.click();
	await expect(over).toHaveCount(0);
});

test('while flo counts, the page says so and calls nothing wrong', async ({ page }) => {
	await changes<Schema['ConnectionsCompared']>(page, '/connections/compare', (a) => {
		a.counting = true;
		a.look = 0;
		for (const x of a.items)
			Object.assign(x, {
				fit: 'not-counted',
				text: 'flo has not counted this time yet.',
				findings: [],
				outside: { in: null, out: null, packets_in: null, packets_out: null },
				// As the API does while it counts: nobody knows when a tunnel last carried something.
				tunnels: x.tunnels.map((t) => ({ tunnel: t.tunnel, last: null }))
			});
	});
	await open(page, PAGE);
	await expect(headline(page)).toHaveText('flo is counting the tunnels');
	await expect(
		page.getByRole('status').filter({ hasText: 'counting the stored days' })
	).toBeVisible();
	await expect(row(page, 'VPN East')).toContainText(/not known.*381 Mbps.*Not counted yet/s);
	await expect(row(page, 'Example partner')).toContainText('Backup, DC2');
	await expect(list(page)).not.toContainText('never seen');
});

test('without a connection, the page says what to do', async ({ page }) => {
	await open(page, PAGE, { scene: 'state=empty,role=admin' });
	await expect(headline(page)).toHaveText('No VPN and no partner yet');
	await expect(list(page)).toContainText('Add one: its gateway outside');
	await expect(page.getByRole('link', { name: 'Import a file' })).toHaveAttribute(
		'href',
		'/admin/imports?kind=connections'
	);
});

test('the form shows the fields that a kind needs, and sends a partner with two tunnels', async ({
	page
}) => {
	const bodies = sent(page, 'POST', '/connections');
	await open(page, PAGE, { scene: 'role=admin' });
	await page.getByRole('button', { name: 'Add a connection' }).click();
	const form = dialog(page);
	const one = form.getByRole('group', { name: 'Tunnel', exact: true });
	// People on a VPN come from anywhere: there is no other end to type, but maybe a port.
	await expect(one).toContainText('The other end is anybody');
	await expect(one.getByLabel('Outside, other end')).toHaveCount(0);
	await expect(one.getByLabel('More ports of the gateway')).toBeVisible();
	await expect(one.getByLabel('Use')).toHaveCount(0);
	await form.getByLabel('Kind').selectOption('Zero trust');
	await expect(one.getByLabel('Or a provider list')).toBeVisible();
	await expect(form.getByLabel('It hides addresses')).toBeVisible();
	await form.getByLabel('Kind').selectOption('Partner');
	await expect(form.getByLabel('What comes out inside')).toHaveCount(0);
	await expect(one.getByLabel('Or a provider list')).toHaveCount(0);
	await form.getByLabel('Name').fill(' Example supplier ');
	await form.getByLabel('Addresses of the partner').fill('192.0.2.40, 2001:db8:40::/64');
	await form.getByLabel('It hides addresses').check();
	await one.getByLabel('Outside, here').fill('203.0.113.92');
	await one.getByLabel('Outside, other end').fill('198.51.100.44');
	await expect(one.getByLabel('More ports of the gateway')).toHaveCount(0);
	await form.getByRole('button', { name: 'Add a tunnel' }).click();
	await expect(part(page, 2).getByLabel('Outside, here')).toBeFocused();
	await expect(part(page, 2).getByLabel('Outside, other end')).toHaveValue('198.51.100.44');
	await part(page, 2).getByLabel('Outside, here').fill('203.0.113.108');
	await part(page, 1).getByLabel('Use').selectOption('Main');
	await part(page, 2).getByLabel('Use').selectOption('Backup');
	await expect(form).toContainText('counts again the days that still have flow records');
	await form.getByRole('button', { name: 'Check' }).click();
	await expect.poll(() => bodies.length).toBe(1);
	const tunnel = (outside: string, use: string) => ({
		outside: [outside],
		other_end: ['198.51.100.44'],
		provider_id: null,
		ends_at_id: null,
		use,
		ports: []
	});
	expect(bodies[0]).toEqual({
		dry: true,
		body: {
			name: 'Example supplier',
			kind: 'partner',
			site_id: null,
			ranges: ['192.0.2.40', '2001:db8:40::/64'],
			hides: true,
			tunnels: [tunnel('203.0.113.92', 'main'), tunnel('203.0.113.108', 'backup')]
		}
	});
});

test('a mistake stands at its tunnel, and stays there when the other one goes', async ({
	page
}) => {
	await open(page, `${PAGE}`, { scene: 'role=admin' });
	await row(page, 'Example partner').getByRole('button', { name: 'Change' }).click();
	await says(
		page,
		'/connections/105?**',
		{
			code: 'invalid',
			fields: [
				{
					field: 'tunnels.1.outside.0',
					message: '198.18.0.1 is an address inside. Give the one that the Internet sees'
				}
			]
		},
		400
	);
	await part(page, 2).getByLabel('Outside, here').fill('198.18.0.1');
	await dialog(page).getByRole('button', { name: 'Check' }).click();
	await expect(part(page, 2)).toContainText('198.18.0.1 is an address inside');
	await expect(part(page, 2).getByLabel('Outside, here')).toBeFocused();
	await part(page, 1).getByRole('button', { name: 'Remove' }).click();
	await expect(dialog(page).getByRole('group', { name: 'Tunnel', exact: true })).toContainText(
		'198.18.0.1 is an address inside'
	);
});
