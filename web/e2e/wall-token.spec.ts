/** Who opens a wall screen: a token, which shows one dashboard, or a person. */
import { expect, test } from '@playwright/test';
import { board, remember, text } from './boards.ts';
import { accessible, live, open } from './open.ts';
import { network, pageNow, quiet, start } from './wall.ts';

test('a screen connects with its token, and shows its own dashboard and nothing else', async ({
	page
}) => {
	await network(page);
	const refused: string[] = [];
	page.on('response', (r) => {
		if (r.status() === 403) refused.push(r.url());
	});
	const token = 'made-up-token';
	await page.route('**/api/v1/session/display', async (route) => {
		if ((route.request().postDataJSON() as { token: string }).token !== token)
			return route.fulfill({
				status: 401,
				contentType: 'application/problem+json',
				json: {
					code: 'wrong_token',
					status: 401,
					title: 'The token is wrong, or it has ended.',
					next: 'Type it again, or ask an admin for a new one.'
				}
			});
		await page
			.context()
			.addCookies([{ name: 'flo_mock', value: 'display%3D101', url: 'http://127.0.0.1:8480' }]);
		const me = (await (await page.request.get('/api/v1/session')).json()) as object;
		return route.fulfill({ json: { me, secret: 'made-up-secret' } });
	});
	await open(page, '/wall/100', { scene: 'state=signed-out' });
	const field = page.getByRole('textbox', { name: 'Token' }).or(page.getByLabel('Token'));
	await accessible(page);
	await field.fill('wrong');
	await page.getByRole('button', { name: 'Connect' }).click();
	await expect(page.getByRole('alert')).toContainText('The token is wrong, or it has ended.');
	await field.fill(token);
	await page.getByRole('button', { name: 'Connect' }).click();
	await expect(page).toHaveURL(/\/wall\/101/);
	await expect(page.getByRole('heading', { level: 1 })).toHaveText('Internet and cloud');
	for (let i = 0; i < 3; i++) {
		await quiet(page);
		await page.keyboard.press('ArrowRight');
	}
	await page.mouse.move(300, 300);
	await expect(page.getByRole('link', { name: 'Back to the dashboard' })).toHaveCount(0);
	expect(page.url()).not.toContain(token);
	expect(refused).toEqual([]);
});

test('a screen with a token sees the map too', async ({ page }) => {
	await network(page);
	const refused: string[] = [];
	page.on('response', (r) => {
		if (r.status() === 403) refused.push(r.url());
	});
	await start(page, '/wall', 'display=100');
	await expect(page).toHaveURL(/\/wall\/100/);
	for (let i = 0; i < 4; i++) await page.keyboard.press('ArrowRight');
	await expect(pageNow(page)).toHaveText('Sites on the map');
	await expect(page.getByRole('button', { name: /^S01 .*, / })).toBeVisible();
	await expect(page.getByRole('button', { name: /^DC5.*, / })).toBeVisible();
	await quiet(page);
	expect(refused).toEqual([]);
});

test('a person chooses a dashboard for this screen', async ({ page }) => {
	await network(page);
	await open(page, '/wall', { scene: 'role=read-only' });
	await accessible(page);
	await page.getByRole('link', { name: 'Internet and cloud' }).click();
	await expect(page).toHaveURL(/\/wall\/101/);
	await expect(page.getByRole('region', { name: 'Traffic by provider' })).toBeVisible();
});

test('a screen with a token names what its dashboard is about', async ({ page }) => {
	const refused: string[] = [];
	page.on('response', (r) => {
		if (r.status() === 403) refused.push(r.url());
	});
	await page.route('**/api/v1/dashboards/200', (route) =>
		route.fulfill({
			json: board({
				content: {
					focus: { time: { last: '6h' }, selection: [{ field: 'site', values: ['101'] }] },
					panels: [text('p1', 'First')]
				}
			})
		})
	);
	await page.route('**/api/v1/wall/names?dashboard=200', (route) =>
		route.fulfill({
			json: { names: [{ kind: 'site', id: '101', name: 'S01', detail: 'Example City' }] }
		})
	);
	await start(page, '/wall', 'display=200');
	await expect(page.getByRole('main')).toContainText('Site S01 Example City, Last 6 hours');
	expect(refused).toEqual([]);
});

test('a screen follows its dashboard, and keeps what was typed at its address', async ({
	page
}) => {
	await network(page);
	const send = await live(page);
	const bars = {
		id: 'p3',
		title: 'Applications',
		visual: 'bars' as const,
		width: 12,
		height: 6,
		query: {
			view: 'counted' as const,
			kind: 'ranking' as const,
			measure: 'bits_per_second' as const,
			group_by: ['app'],
			time: { last: '24h' }
		}
	};
	const about = (last: string, ...sites: string[]) => ({
		focus: { time: { last }, selection: sites.map((id) => ({ field: 'site', values: [id] })) },
		panels: [bars]
	});
	const store = await remember(page, board({ name: 'All sites', content: about('6h') }));
	const asked: string[] = [];
	page.on('request', (r) => {
		if (!r.url().endsWith('/query')) return;
		const q = r.postDataJSON() as { kind: string; time: unknown; selection: unknown[] };
		const [says, last] = [`${JSON.stringify(q.time)} ${q.selection.length}`, asked.at(-1)];
		// After a change of the settings each question is asked again.
		if (q.kind === 'ranking' && says !== last) asked.push(says);
	});
	const head = page.getByRole('main').locator('header').first();
	await start(page, '/wall', 'display=200');
	await expect(head).toContainText('Last 6 hours');
	await quiet(page);

	store.boards[0] = board({ revision: 4, name: 'Site S01', content: about('1h', '101') });
	await send('settings');
	await expect(head).toContainText('Last hour');
	await expect(head).toContainText('Site S01');
	await quiet(page);
	expect(asked).toEqual(['{"last":"6h"} 0', '{"last":"1h"} 1']);

	// It loads itself again after an update of flo. The dashboard can have changed while it was off.
	store.boards[0] = board({ revision: 5, name: 'All sites', content: about('7d') });
	await page.reload();
	await expect(head).toContainText('Last 7 days');
	await quiet(page);
	expect(asked.slice(2)).toEqual(['{"last":"7d"} 0']);

	await page.goto('/wall/200?t=1h&open=1');
	await expect(head).toContainText('Last hour');
	store.boards[0] = board({ revision: 6, name: 'Every site', content: about('6h') });
	await send('settings');
	await expect(page.getByRole('heading', { level: 1 })).toHaveText('Every site');
	await expect(head).toContainText('Last hour');
});
