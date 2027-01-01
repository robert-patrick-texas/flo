/** By which gateway each site reaches the outside: the panels Ways and Site by gateway, on the pages about something outside. */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import {
	accessible,
	answers,
	bodies,
	facts,
	headline,
	noSidewaysScroll,
	open,
	panel,
	quiet
} from './open.ts';

type Schema = components['schemas'];
type Row = Schema['Row'];
const THERE = '203.0.113.49';
const GATES: Record<string, Schema['Key']> = {
	'201': { id: '201', name: 'DC1', detail: 'Data center 1', seen_as: ['192.0.2.10', '192.0.2.11'] },
	'202': { id: '202', name: 'DC2', detail: 'Data center 2', seen_as: ['192.0.2.26'] },
	'135': { id: '135', name: 'S35', detail: 'Its own line' },
	'0': { id: '0', name: 'Not seen' }
};
/** Each site with its gateway, and what goes out and in. S22 shares two all the time. S30 goes by DC1 for the first half, and then by DC2. */
const SITES: [id: string, name: string, gateway: string, out: number, back: number][] = [
	['101', 'S01', '201', 3_000_000, 90_000_000],
	['122', 'S22', '201', 600_000, 5_800_000],
	['122', 'S22', '202', 400_000, 4_200_000],
	['130', 'S30', '201', 50_000, 500_000],
	['130', 'S30', '202', 50_000, 500_000],
	['114', 'S14', '201', 40_000, 0],
	['114', 'S14', '202', 0, 900_000],
	['135', 'S35', '135', 20_000, 300_000],
	['101', 'S01', '0', 90_000, 0]
];
const sum = (rows: readonly Row[], d: 'in' | 'out'): number =>
	rows.reduce((n, r) => n + (r[d] ?? 0), 0);

/** Gives the answers about gateways, and what was asked. */
async function ways(page: Page, inside = '198.18.3.16'): Promise<Schema['Query'][]> {
	const asked: Schema['Query'][] = [];
	await facts(page, `/explain/address/${THERE}`, { scope: 'internet' });
	await answers(page, (a, q) => {
		if (!q.group_by?.includes('gateway')) return;
		asked.push(q);
		const bySite = q.group_by.length > 1;
		if (q.kind === 'series') {
			const n = a.points ?? 0;
			const half = (first: boolean): number[] =>
				Array.from({ length: n }, (_, i) => (i < n / 2 === first ? 1000 : 0));
			const row = (id: string, g: string, points: number[]): Row => ({
				key: [{ id, name: `S${id.slice(1)}` }, GATES[g] ?? { id: g, name: g }],
				in: 1,
				out: 1,
				points_in: points,
				points_out: points
			});
			a.rows = ['201', '202'].flatMap((g) => [
				row('130', g, half(g === '201')),
				row('122', g, Array<number>(n).fill(1000))
			]);
			return;
		}
		const nothing = q.selection?.some((t) => t.field === 'far.host' && t.values.includes(inside));
		if (nothing) {
			Object.assign(a, { rows: [], total: { key: [], in: 0, out: 0 } });
			return;
		}
		const rows: Row[] = bySite
			? SITES.map(([id, name, g, out, back]) => ({
					key: [{ id, name }, GATES[g] ?? { id: g, name: g }],
					out,
					in: back
				}))
			: Object.values(GATES).map((key) => {
					const own = SITES.filter((s) => s[2] === key.id);
					const hosts = q.measure === 'hosts';
					return {
						key: [key],
						out: hosts ? 9 : own.reduce((n, s) => n + s[3], 0),
						in: hosts ? 12 : own.reduce((n, s) => n + s[4], 0)
					};
				});
		rows.sort((x, y) => (y.in ?? 0) - (x.in ?? 0)); // as flo does
		Object.assign(a, { rows, rest: { count: 0, row: { key: [], in: 0, out: 0 } } });
		a.total = { key: [], in: sum(rows, 'in'), out: sum(rows, 'out') };
	});
	return asked;
}
const lines = (page: Page, name: string) => panel(page, name).locator('tbody tr');

test('the ways to an address outside stand first on its page', async ({ page }) => {
	const asked = await ways(page);
	const all = bodies<Schema['Query']>(page, '/query');
	await open(page, `/hosts/${THERE}`);
	await expect(lines(page, 'Ways')).toHaveCount(3);
	await expect(page.locator('main section[aria-label]').first()).toHaveAttribute(
		'aria-label',
		'Ways'
	);
	await expect(lines(page, 'Ways').first()).toContainText(/DC1\s*Data center 1/);
	await expect(lines(page, 'Ways').first()).toContainText('3.69 MB');
	await expect(lines(page, 'Ways').first()).toContainText('96.3 MB');
	await expect(lines(page, 'Ways').first()).toContainText('192.0.2.10');
	// Four sites, and twelve hosts got answers there.
	await expect(lines(page, 'Ways').first().locator('td').nth(2)).toHaveText('4');
	await expect(lines(page, 'Ways').first().locator('td').nth(3)).toHaveText('12');
	await expect(panel(page, 'Ways')).toContainText('Not seen: 90.0 kB out');
	await expect(lines(page, 'Ways').nth(2)).toContainText(/S35\s*Its own line/);

	const sites = lines(page, 'Site by gateway');
	await expect(sites.nth(0)).toContainText('Out by DC1, in by DC2');
	await expect(sites.nth(1)).toContainText('Two gateways share it');
	await expect(sites.filter({ hasText: 'S30' })).toContainText(
		/DC1 until .*, then DC2\s*the same\s*Changed at/
	);
	await expect(sites.filter({ hasText: 'S35' })).toContainText('100% its own line');
	// The address is the far end of each question, and the near one where hosts are counted.
	expect(all.length).toBeGreaterThan(4);
	for (const q of asked) {
		const fields = (q.selection ?? []).map((t) => t.field);
		expect(fields).toEqual(
			expect.arrayContaining(
				q.measure === 'hosts' ? ['near.host', 'near.scope'] : ['far.host', 'far.scope']
			)
		);
	}
	await quiet(page);
	await accessible(page);
});

test('an address outside has its own in and out at the top, and the page says so', async ({
	page
}) => {
	await ways(page);
	const turned = 'so it calls that In';
	const received = 'In is what this address received from you.';
	for (const path of [`/hosts/${THERE}`, `/explore?is=host:${THERE}`]) {
		await open(page, path);
		await expect(panel(page, 'Ways'), path).toContainText(turned);
		await expect(page.locator('.lead'), path).toContainText(received);
		await expect(page.getByRole('table', { name: 'Who started what' }), path).toContainText(
			'Started by this address'
		);
	}
	// At the other end it changes nothing: the top of the page counts for your network, as Ways does.
	await open(page, `/explore?is=far.host:${THERE}`);
	await expect(lines(page, 'Ways')).toHaveCount(3);
	await expect(panel(page, 'Ways')).not.toContainText(turned);
	await expect(page.locator('.lead')).not.toContainText(received);
	await expect(page.getByRole('table', { name: 'Who started what' })).toContainText(
		'Started at the site'
	);
});

test('with a site beside it, the in and out are those of the site, and no word turns them round', async ({
	page
}) => {
	await ways(page);
	await open(page, `/explore?is=host:${THERE}&is=site:114`);
	await expect(lines(page, 'Ways')).toHaveCount(3);
	await expect(page.locator('.lead')).toContainText(' in, ');
	await expect(page.locator('.lead')).not.toContainText('this address received');
	await expect(panel(page, 'Ways')).not.toContainText('calls that In');
	await expect(page.getByRole('table', { name: 'Who started what' })).toContainText(
		'Started at the site'
	);
});

test('the top explains In only where it stands, and where it is that of the address', async ({
	page
}) => {
	await ways(page);
	const lead = page.locator('.lead');
	// What the routers of a line saw goes in and out of its interfaces.
	for (const rest of ['&dir=out', '&is=circuit:801']) {
		await open(page, `/explore?is=host:${THERE}${rest}`);
		await expect(lead, rest).toContainText(' out on average');
		await quiet(page);
		await expect(lead, rest).not.toContainText('this address received');
	}
	await answers(page, (a) => {
		Object.assign(a, { rows: [], total: { key: [], in: 0, out: 0 } });
	});
	await open(page, `/explore?is=host:${THERE}`);
	await expect(headline(page)).toContainText('no traffic');
	await quiet(page);
	await expect(lead).not.toContainText('this address received');
});

test('an address inside has no ways', async ({ page }) => {
	await ways(page);
	await open(page, '/hosts/198.18.3.16');
	await expect(headline(page)).toContainText('198.18.3.16');
	await quiet(page);
	await expect(panel(page, 'Ways')).toHaveCount(0);
});

test('Internet and cloud has them for all of the Internet, and Explore for a provider', async ({
	page
}) => {
	await ways(page);
	await open(page, '/insight/internet?dir=in');
	await expect(lines(page, 'Ways')).toHaveCount(3);
	await expect(lines(page, 'Ways').first()).toContainText('3.69 MB'); // both ways, whatever the page is about
	await page.goto('/explore?is=far.provider:1301');
	await expect(lines(page, 'Site by gateway')).toHaveCount(5);
	await page.goto('/explore');
	await quiet(page);
	await expect(panel(page, 'Ways')).toHaveCount(0);
});

test('Explore has them for each selection with an outside end', async ({ page }) => {
	const asked = await ways(page);
	for (const is of [
		'far.range:1',
		'far.site:1',
		'scope:internet',
		'class:internet',
		'site:1',
		'near.scope:internet'
	]) {
		await open(page, `/explore?is=${is}`);
		await expect(lines(page, 'Ways'), is).toHaveCount(3);
	}
	// The outside is the far end, however it was chosen.
	// Only the question about hosts asks from the outside, and it comes last.
	const last = asked.filter((q) => q.measure !== 'hosts').at(-1);
	expect(last?.selection?.map((t) => t.field)).toContain('far.scope');
	// An address on the overview too. One inside has no ways, and no empty panel.
	const search = page.getByRole('combobox', { name: 'Search' });
	for (const [text, ways] of [
		[`address:${THERE}`, 3],
		['address:198.18.3.16', 0],
		['far.host:198.18.3.16', 0]
	] as const) {
		await open(page, '/explore');
		await search.fill(text);
		await page.keyboard.press('Enter');
		await expect(page.getByRole('link', { name: 'This address', exact: true })).toBeVisible();
		await quiet(page);
		await expect(lines(page, 'Ways'), text).toHaveCount(ways);
		await expect(panel(page, 'Ways'), text).toHaveCount(ways ? 1 : 0);
	}
});

test('on a phone, for a read-only account', async ({ page }) => {
	await ways(page);
	await open(page, '/insight/internet', { width: 390, scene: 'role=read-only' });
	await expect(lines(page, 'Ways').first()).toContainText('96.3 MB');
	await quiet(page);
	await noSidewaysScroll(page);
});

test('a long period reads each flow record, so a person asks for it, and once', async ({
	page
}) => {
	const asked = await ways(page);
	const show = panel(page, 'Ways').getByRole('button', { name: 'Show the ways' });
	for (const path of ['/insight/internet?t=7d', '/explore?is=far.provider:1301&t=7d']) {
		asked.length = 0;
		await open(page, path);
		await expect(panel(page, 'Ways')).toContainText('flo reads 7 days of records for this');
		await quiet(page);
		expect(asked, path).toEqual([]);
		await accessible(page);
		await show.click();
		await expect(lines(page, 'Ways'), path).toHaveCount(3);
		await expect(lines(page, 'Site by gateway'), path).toHaveCount(5);
		await quiet(page);
		// Exact times do not follow the clock. Else flo would read the week again each minute.
		expect(asked).toHaveLength(4);
		for (const { time } of asked)
			expect(Date.parse(time.to ?? '') - Date.parse(time.from ?? '')).toBe(7 * 86_400_000);
	}
	// Another period is another question.
	await page.goto('/insight/internet?t=30d');
	await expect(show).toBeVisible();
	// One address is a small part of the records.
	await page.goto(`/hosts/${THERE}?t=7d`);
	await expect(lines(page, 'Ways')).toHaveCount(3);
});

test('a selection without ways says so after the click', async ({ page }) => {
	await ways(page);
	await answers(page, (a, q) => {
		if (q.group_by?.includes('gateway'))
			Object.assign(a, { rows: [], total: { key: [], in: 0, out: 0 } });
	});
	await open(page, '/explore?is=far.range:1&t=7d');
	await panel(page, 'Ways').getByRole('button', { name: 'Show the ways' }).click();
	await expect(panel(page, 'Ways')).toContainText('No traffic matches');
});
