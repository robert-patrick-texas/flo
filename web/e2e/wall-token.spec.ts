/** Who opens a wall screen: a token, which shows one dashboard, or a person. */
import { expect, test } from '@playwright/test';
import { board, text } from './boards.ts';
import { accessible, open } from './open.ts';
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
					code: 'not_signed_in',
					status: 401,
					title: 'This token does not open flo.',
					next: 'Ask an admin for another one.'
				}
			});
		await page
			.context()
			.addCookies([{ name: 'flo_mock', value: 'display%3D101', url: 'http://127.0.0.1:8480' }]);
		const me = await page.request.get('/api/v1/session');
		return route.fulfill({ response: me });
	});
	await open(page, '/wall/100', { scene: 'state=signed-out' });
	const field = page.getByRole('textbox', { name: 'Token' }).or(page.getByLabel('Token'));
	await accessible(page);
	await field.fill('wrong');
	await page.getByRole('button', { name: 'Connect' }).click();
	await expect(page.getByRole('alert')).toContainText('This token does not open flo.');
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
