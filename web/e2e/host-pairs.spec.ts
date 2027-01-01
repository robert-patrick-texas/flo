/** Relationships, Hosts: the list Host pairs, and what two hosts did by the hour. */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { accessible, noSidewaysScroll, open, panel } from './open.ts';

type Schema = components['schemas'];
const PAGE = '/insight/relationships?view=hosts';
const selection = (page: Page): string => decodeURIComponent(new URL(page.url()).search);

/** The page with one host chosen, through the list of the busiest. */
async function chosenHost(
	page: Page,
	scene = 'role=operator'
): Promise<Schema['HostPairsQuery'][]> {
	const asked: Schema['HostPairsQuery'][] = [];
	page.on('request', (r) => {
		if (r.url().endsWith('/relations/pairs'))
			asked.push(r.postDataJSON() as Schema['HostPairsQuery']);
	});
	await open(page, PAGE, { scene });
	await panel(page, 'Busiest hosts').locator('li button').first().click();
	await expect(panel(page, 'Host pairs')).toBeVisible();
	return asked;
}

test('host pairs: since when, sorted by the server, and a click chooses the two', async ({
	page
}) => {
	const asked = await chosenHost(page);
	const list = panel(page, 'Host pairs');
	await expect(list).toContainText('6 rows, the busiest first');
	const files = list.getByRole('row', { name: /dc1-fs-001/ });
	await expect(files).toContainText(/198\.18\.100\.31, DC1.*File services.*1\.12 MB.*51\.2 MB/);
	const threat = list.getByRole('row', { name: /198\.51\.100\.241/ });
	await expect(threat).toContainText('Threat range 198.51.100.240/28');
	await expect(threat).toContainText('none seen');
	// Nobody knows who began with this one, and the chosen host stands on the other side of the answer.
	await expect(list.getByRole('row', { name: /198\.18\.0\.9/ })).toContainText('Not known');
	expect(asked.at(-1)?.selection?.[0]?.field).toMatch(/host$/);
	for (const [head, order] of [
		['Hours', '-hours'],
		['First', 'first'],
		['First', '-first'],
		['Received', '-received']
	] as const) {
		await list.getByRole('button', { name: new RegExp(`^${head}`) }).click();
		await expect.poll(() => asked.at(-1)?.order).toBe(order);
	}
	await expect(panel(page, 'The two hosts by the hour')).toHaveCount(0);
	const hours: Schema['Query'][] = [];
	page.on('request', (r) => {
		if (r.url().endsWith('/api/v1/query')) hours.push(r.postDataJSON() as Schema['Query']);
	});
	await list.getByRole('button', { name: 'dc1-fs-001' }).click();
	await expect(panel(page, 'The two hosts by the hour').locator('svg').first()).toBeVisible();
	expect(hours.find((q) => q.step === 3600)?.selection?.map((t) => t.field)).toContain('far.host');
	await expect.poll(() => asked.at(-1)?.selection).toHaveLength(2);
	// No address of a host stands in the address of the page.
	expect(selection(page)).not.toMatch(/\d+\.\d+\.\d+\.\d+/);
	await expect(list.getByRole('link', { name: 'Open Conversations' })).toHaveAttribute(
		'href',
		/^\/explore\/conversations/
	);
	await accessible(page);
});

test('host pairs: a row that moved to the next page is there once', async ({ page }) => {
	await page.route('**/relations/pairs', async (route) => {
		const { cursor, ...body } = route.request().postDataJSON() as Schema['HostPairsQuery'];
		const response = await route.fetch({ postData: body });
		const json = (await response.json()) as Schema['HostPairs'];
		if (cursor) {
			const last = json.items.slice(-1);
			const next = last.map((p) => ({
				...p,
				server: { ...p.server, name: 'next', id: '198.18.7.7' }
			}));
			json.items = [...last, ...next];
		} else json.next = '1.2.0.0.6';
		await route.fulfill({ response, json });
	});
	await chosenHost(page);
	const list = panel(page, 'Host pairs');
	await list.getByRole('button', { name: 'Show more' }).click();
	await expect(list.getByRole('button', { name: 'next' })).toBeVisible();
	await expect(list).toContainText('7 shown');
	await expect(list.getByRole('row')).toHaveCount(8);
});

test('host pairs: a read-only account sees no threat range', async ({ page }) => {
	await chosenHost(page, 'role=read-only');
	const row = panel(page, 'Host pairs').getByRole('row', { name: /198\.51\.100\.241/ });
	await expect(row).toContainText('Internet');
	await expect(panel(page, 'Host pairs')).not.toContainText(/threat|198\.51\.100\.240/i);
});

test('host pairs on a phone, and Inbound changes nothing', async ({ page }) => {
	await page.setViewportSize({ width: 390, height: 844 });
	await chosenHost(page);
	await expect(panel(page, 'Host pairs').getByRole('row')).toHaveCount(7);
	await noSidewaysScroll(page);
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.getByRole('button', { name: 'Inbound' }).click();
	await expect(panel(page, 'Host pairs')).toContainText('The list shows both ways');
});

for (const [state, said] of [
	['empty', /no traffic|Nothing/i],
	['failed', /does not answer/]
] as const)
	test(`host pairs, ${state}: the list says so and the graph stays`, async ({ page }) => {
		await chosenHost(page, `role=operator,state=${state},only=listHostPairs`);
		await expect(panel(page, 'Host pairs')).toContainText(said);
		await expect(panel(page, 'Who talks to whom').locator('canvas')).toBeVisible();
	});
