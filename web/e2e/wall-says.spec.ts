/** What a wall screen says of itself: it stands alone, so nobody can look up what is missing. */
import { expect, test } from '@playwright/test';
import { board, remember } from './boards.ts';
import { accessible, answers, status } from './open.ts';
import { cut, network, note, quiet, shown, start } from './wall.ts';

test('without the circuits the page of all sites does not say that all is well', async ({
	page
}) => {
	await network(page);
	await page.route('**/api/v1/capacity/circuits', (route) =>
		route.fulfill({
			status: 503,
			contentType: 'application/problem+json',
			json: {
				code: 'database_away',
				status: 503,
				title: 'The flow database does not answer.',
				next: ''
			}
		})
	);
	await start(page, '/wall/100');
	await page.keyboard.press('ArrowRight');
	await expect(
		page.getByRole('heading', { level: 2, name: 'The circuits are not known' })
	).toBeVisible();
	await expect(page.getByText('▲ The circuits are not known.')).toBeVisible();
	// flo could not ask, and that says nothing of whether they were measured.
	await expect(shown(page).getByText('Not fully measured')).toHaveCount(0);
});

test('a circuit that nobody measured keeps the page of all sites from calling its site well', async ({
	page
}) => {
	await network(page, { backup: true });
	await start(page, '/wall/100');
	await page.keyboard.press('ArrowRight');
	await expect(
		page.getByRole('heading', { level: 2, name: '105 sites not fully measured' })
	).toBeVisible();
	await expect(page.locator('.every ul .unknown')).toHaveText(/105\s*Not fully measured/);
	await accessible(page);
});

test('before the first flow the last line says so, and gives no age', async ({ page }) => {
	await status(page, { age_seconds: 0, newest: '0001-01-01T00:00:00Z' });
	await start(page, '/wall/101', 'state=empty');
	await expect(page.locator('footer')).toContainText('No flow has arrived yet');
	await expect(page.locator('footer')).not.toContainText('Newest data');
});

for (const [newest, says] of [
	['0001-01-01T00:00:00Z', 'No flow has arrived yet'],
	['2026-12-20T00:00:00Z', 'No data in this period']
] as const)
	test(`a wall without any data says "${says}", and calls nothing unchanged`, async ({ page }) => {
		await answers(page, (a) => {
			for (const info of [a.info, a.before]) {
				if (!info) continue;
				info.newest = newest;
				info.coverage = { status: 'none', share: 0, lost: 0, silent: [], notes: [] };
			}
			a.rows = [];
			a.total = { ...a.total, in: null, out: null };
		});
		await start(page, '/wall/100');
		await expect(shown(page).getByRole('heading', { level: 2 })).toHaveText(says);
		await expect(shown(page).getByText('▲ Not known: this period has no data')).toBeVisible();
		await expect(shown(page).getByText('Nothing changed')).toHaveCount(0);
		await expect(shown(page).getByRole('slider')).toHaveCount(0);
		await accessible(page);
	});

test('numbers have a page of their own beside a map, and the map names what it is narrowed to', async ({
	page
}) => {
	await network(page);
	const query = {
		view: 'counted' as const,
		measure: 'bits_per_second' as const,
		time: { last: '6h' }
	};
	await remember(
		page,
		board({
			content: {
				focus: { time: { last: '6h' } },
				panels: [
					{
						id: 'm1',
						title: 'The map',
						visual: 'map',
						width: 12,
						height: 7,
						query: {
							...query,
							kind: 'ranking',
							group_by: ['near.site'],
							selection: [{ field: 'far.organization', values: ['401'] }]
						}
					},
					{
						id: 'n1',
						title: 'Average rate',
						visual: 'number',
						width: 3,
						height: 2,
						query: { ...query, kind: 'total' }
					}
				]
			}
		})
	);
	await page.setViewportSize({ width: 1920, height: 1080 });
	await start(page, '/wall/200');
	await expect(page.getByRole('list', { name: 'Pages of this screen' }).locator('li')).toHaveText([
		'Average rate',
		'The map'
	]);
	await page.keyboard.press('ArrowRight');
	const map = shown(page).getByRole('region', { name: 'The map' });
	await expect(map.locator('.note')).toHaveText(/\w/);
	await expect(map.locator('.note')).not.toContainText('number 401');
	await expect(map.getByRole('group', { name: /^Map of sites/ })).toBeVisible();
	await quiet(page);
	await expect(shown(page)).toHaveCount(1);
	expect(await cut(page)).toEqual([]);
});

test('a wall never says that no alert is open: it does not show those about watched ranges', async ({
	page
}) => {
	await page.route('**/api/v1/wall/today', async (route) => {
		const response = await route.fetch();
		await route.fulfill({
			response,
			json: { ...(await response.json()), open: 0, needs_a_look: [] }
		});
	});
	await start(page, '/wall/100');
	await expect(page.getByText('No open alert to show here')).toBeVisible();
	await expect(page.getByText('No open alert', { exact: true })).toHaveCount(0);
});

for (const notes of [[], [note(), note(), note()]])
	test(`while nobody looks at the rules, the wall says so above ${notes.length} alerts`, async ({
		page
	}) => {
		await status(page, { alerts_checked_seconds: 5 * 3600 });
		await network(page, { notes });
		await page.setViewportSize({ width: 1920, height: 1080 });
		await start(page, '/wall/100');
		await expect(page.getByText('▲ Alerts are not checked')).toBeVisible();
		await expect(page.getByText(note().title)).toHaveCount(notes.length);
		await expect(page.getByText('No open alert to show here')).toHaveCount(0);
		await quiet(page);
		expect(await cut(page)).toEqual([]);
		await accessible(page);
		await page.screenshot({ path: `test-results/wall-unchecked-${notes.length}.png` });
	});

for (const notes of [[], [note()]])
	test(`without a rule that is on, the wall says so in place of ${notes.length} alerts`, async ({
		page
	}) => {
		await status(page, { alert_rules_on: 0 });
		await network(page, { notes });
		await page.setViewportSize({ width: 1920, height: 1080 });
		await start(page, '/wall/100');
		await expect(page.getByText(note().title)).toHaveCount(notes.length);
		await expect(page.getByText('No alert rule is on')).toHaveCount(1 - notes.length);
		await expect(page.getByText('No open alert to show here')).toHaveCount(0);
		await expect(page.getByText('Alerts are not checked')).toHaveCount(0);
		await quiet(page);
		expect(await cut(page)).toEqual([]);
		await accessible(page);
		await page.screenshot({ path: `test-results/wall-no-rule-${notes.length}.png` });
	});

test('on a phone the wall shows as many rows as fit whole', async ({ page }) => {
	await network(page, { backup: true });
	await page.setViewportSize({ width: 390, height: 844 });
	for (const id of [100, 101]) {
		await start(page, `/wall/${id}`);
		const pages = page.getByRole('list', { name: 'Pages of this screen' }).locator('li');
		for (let i = await pages.count(); i > 0; i--) {
			await quiet(page);
			expect(await cut(page), (await shown(page).getAttribute('aria-label')) ?? '').toEqual([]);
			await page.keyboard.press('ArrowRight');
			await expect(shown(page)).toHaveCount(1);
		}
	}
	await start(page, '/wall/100');
	await page.keyboard.press('ArrowRight');
	await expect(shown(page)).toHaveCount(1);
	const foot = shown(page).locator('.every > p');
	await expect(foot).toContainText('against its rate');
	expect(await foot.evaluate((p) => p.scrollHeight - p.clientHeight)).toBeLessThanOrEqual(0);
});
