/** Top talkers: eight lists from one question. */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import {
	accessible,
	bodies,
	changes,
	headline,
	noSidewaysScroll,
	open,
	panel,
	quiet,
	says
} from './open.ts';

type Schema = components['schemas'];
const LISTS = [
	'Volume',
	'Received',
	'Sent',
	'Packets',
	'Connections',
	'Most clients',
	'Most destinations',
	'Grew most'
];
const rowsOf = (page: Page, list: string) => panel(page, list).getByRole('listitem');
const asked = (page: Page) => bodies<Schema['TopTalkersQuery']>(page, '/top-talkers');

/** How many lists stand beside each other in the first row. */
async function beside(page: Page): Promise<number> {
	const tops: (number | undefined)[] = [];
	for (const list of LISTS) tops.push((await panel(page, list).boundingBox())?.y);
	return tops.filter((y) => y === tops[0]).length;
}

for (const { theme, width, columns } of [
	{ theme: 'light', width: 1440, columns: 2 },
	{ theme: 'dark', width: 2560, columns: 4 },
	{ theme: 'lightcb', width: 390, columns: 1 }
])
	test(`eight lists of ten in ${theme} at ${width}`, async ({ page }) => {
		const questions = asked(page);
		await open(page, '/explore/talkers', { theme, width });
		await expect(headline(page)).toContainText('% of traffic is');
		await quiet(page);
		for (const list of LISTS) await expect(rowsOf(page, list)).toHaveCount(10);
		await expect(rowsOf(page, 'Grew most').first()).toContainText('new');
		await expect(panel(page, 'Most clients')).toContainText('Hosts that contacted it');
		await expect(panel(page, 'Most destinations')).toContainText('Hosts it contacted');
		expect(await beside(page)).toBe(columns);
		expect(questions).toHaveLength(1);
		expect(questions[0]).toMatchObject({ by: 'host', direction: 'both' });
		await expect(page.getByText('Each with all of its own traffic.')).toBeVisible();
		await noSidewaysScroll(page);
		await accessible(page);
	});

test('with a host chosen, a list of hosts says that it still has others', async ({ page }) => {
	const all = page.getByText('so that you can choose another one');
	await open(page, '/explore/talkers');
	await quiet(page);
	await expect(all).toHaveCount(0);
	await open(page, '/explore/talkers?is=host:198.18.3.16');
	await expect(all).toContainText('These are not only your choice');
	await all.getByRole('link', { name: 'Conversations' }).click();
	await expect(page).toHaveURL(/\/explore\/conversations\?/);
	await expect(headline(page)).toContainText('198.18.3.16');
	// With a site beside it, the others are of that site alone.
	await open(page, '/explore/talkers?is=host:198.18.3.16&is=site:103');
	await expect(all).toContainText('These are not only your choice');
	// A site narrows a list of hosts, and not one of sites.
	await open(page, '/explore/talkers?is=site:101');
	await quiet(page);
	await expect(all).toHaveCount(0);
	await open(page, '/explore?is=host:198.18.3.16');
	for (const title of ['Busiest hosts', 'Hosts contacting the most hosts'])
		await expect(panel(page, title)).toContainText('Not only your choice');
	await expect(panel(page, 'Busiest sites')).not.toContainText('Not only your choice');
});

test('it stands after Overview, and the rows can be sites or applications', async ({ page }) => {
	const questions = asked(page);
	await open(page, '/explore');
	const views = page.getByRole('navigation', { name: 'Views of Explore' }).getByRole('link');
	await expect(views.nth(1)).toHaveText('Top talkers');
	await views.nth(1).click();
	await expect(page).toHaveTitle('Top talkers · All sites · flo');
	await page.getByLabel('Rows').selectOption('Sites');
	await expect(rowsOf(page, 'Volume').first()).toContainText('S01');
	await expect(page).toHaveURL(/rows=site/);
	await page.getByLabel('Rows').selectOption('Applications');
	await expect(rowsOf(page, 'Volume').filter({ hasText: 'Backup' })).toHaveCount(1);
	// Nobody begins a connection to an application.
	await expect(panel(page, 'Most clients')).toContainText('Hosts that began to use it');
	await expect(panel(page, 'Most destinations')).toContainText('Hosts contacted with it');
	await expect(page.getByText('Each with all of its own traffic.')).toHaveCount(0);
	expect(questions.map((q) => q.by)).toEqual(['host', 'site', 'app']);
});

test('a click narrows the selection, and the list keeps its rows', async ({ page }) => {
	const questions = asked(page);
	await open(page, '/explore/talkers?rows=site');
	await rowsOf(page, 'Most clients').getByRole('button').first().click();
	await expect(page).toHaveURL(/is=site%3A\d+/);
	await quiet(page);
	await expect(rowsOf(page, 'Most clients')).toHaveCount(10);
	await expect(rowsOf(page, 'Most clients').getByRole('button').first()).toHaveAttribute(
		'aria-pressed',
		'true'
	);
	// A chart by site asks for all sites, and dims the others.
	expect(questions.every((q) => (q.selection ?? []).length === 0)).toBe(true);
	await page.getByLabel('Rows').selectOption('Hosts');
	await expect.poll(() => questions.at(-1)?.selection?.[0]?.field).toBe('site');
});

test('All makes one list 50 rows long without a new question, and the others keep ten', async ({
	page
}) => {
	const questions = asked(page);
	await open(page, '/explore/talkers?rows=site');
	const all = panel(page, 'Most clients').getByRole('button', { name: 'All: Most clients' });
	await all.click();
	await expect(rowsOf(page, 'Most clients')).toHaveCount(50);
	await expect(rowsOf(page, 'Volume')).toHaveCount(10);
	await expect(all).toHaveAttribute('aria-pressed', 'true');
	await quiet(page);
	await noSidewaysScroll(page);
	await all.click();
	await expect(rowsOf(page, 'Most clients')).toHaveCount(10);
	expect(questions).toHaveLength(1);
	expect(questions[0]?.limit).toBe(50);
});

test('what a list lacks stands in it, with what to choose, and the others stay', async ({
	page
}) => {
	const note = 'The answer would read too many flows. Choose a shorter period, or select less.';
	await changes<Schema['TopTalkers']>(page, '/top-talkers', (t) => {
		for (const list of [t.connections, t.destinations]) Object.assign(list, { rows: [], note });
		t.received.rows = [];
		t.grew.rows = [];
		Object.assign(t.clients, { about: true, unstarted: 0.134 });
		const first = t.volume.rows[0];
		if (!first) return;
		first.server = { kind: 'server', id: '101', name: 'Payroll' };
		first.key.name = 'pay-1.example.com';
	});
	await open(page, '/explore/talkers');
	await expect(panel(page, 'Connections')).toContainText(note);
	await expect(panel(page, 'Most destinations')).toContainText(note);
	await expect(panel(page, 'Most clients')).toContainText(
		'These numbers are estimates: there are too many records to count one by one. Nobody knows who began 13% of the traffic.'
	);
	await expect(rowsOf(page, 'Volume').first()).toContainText('Payroll');
	await expect(rowsOf(page, 'Volume').first()).toContainText('pay-1');
	await expect(rowsOf(page, 'Volume').first()).not.toContainText('example.com');
	await expect(panel(page, 'Grew most')).toContainText('Nothing grew.');
	await expect(panel(page, 'Received')).toContainText('No traffic in this period.');
	await panel(page, 'Volume').getByRole('button', { name: 'Table: Volume' }).click();
	await expect(panel(page, 'Volume').getByRole('row').nth(1)).toContainText('Payroll');
	await expect(panel(page, 'Volume').getByRole('row').nth(1)).toContainText('pay-1.example.com');
	await accessible(page);
});

test('a growth that is not sure says so below its rows', async ({ page }) => {
	const note = 'Not sure what grew. This period: 100% covered. The period before: 40.0% covered.';
	await changes<Schema['TopTalkers']>(page, '/top-talkers', (t) => void (t.grew.note = note));
	await open(page, '/explore/talkers');
	await expect(rowsOf(page, 'Grew most')).toHaveCount(10);
	await expect(panel(page, 'Grew most')).toContainText(note);
});

test('a failure stays in the lists, and the headline goes on', async ({ page }) => {
	await says(page, '/top-talkers', { title: 'The answer took too long, so flo stopped.' }, 503);
	await open(page, '/explore/talkers');
	await expect(panel(page, 'Volume').getByRole('alert')).toContainText('took too long');
	await expect(headline(page)).toContainText('% of traffic is');
});

for (const role of ['read-only', 'operator', 'admin'])
	test(`${role} sees Top talkers`, async ({ page }) => {
		const refused: string[] = [];
		page.on('response', (r) => void (r.status() >= 400 && refused.push(r.url())));
		await open(page, '/explore/talkers?is=site:101', { scene: `role=${role}` });
		await quiet(page);
		await expect(rowsOf(page, 'Volume')).toHaveCount(10);
		await expect(page.getByText('Each with all of its own traffic.')).toHaveCount(0);
		expect(refused).toEqual([]);
	});
