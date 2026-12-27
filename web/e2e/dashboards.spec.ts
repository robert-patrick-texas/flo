/** Dashboards: opening, narrowing, the states and the roles. dashboards-edit.spec.ts and dashboards-keep.spec.ts change them. */
import { expect, test, type Page } from '@playwright/test';
import { panel } from './boards.ts';
import { accessible, noSidewaysScroll, open } from './open.ts';

/** Every question that the page asks. */
function questions(page: Page): Record<string, unknown>[] {
	const all: Record<string, unknown>[] = [];
	page.on('request', (r) => {
		if (r.url().endsWith('/api/v1/query')) all.push(r.postDataJSON() as Record<string, unknown>);
	});
	return all;
}

for (const [theme, width] of [
	['light', 1440],
	['dark', 1000],
	['light-cb', 390]
] as const)
	test(`the list and both dashboards of flo, in ${theme} at ${width}`, async ({ page }) => {
		await open(page, '/dashboards', { theme, width });
		await expect(page.getByRole('link', { name: 'Network today' })).toBeVisible();
		await accessible(page);
		await noSidewaysScroll(page);
		await page.getByRole('link', { name: 'Network today' }).click();
		await expect(panel(page, 'Busiest sites').getByRole('button', { name: /^S01/ })).toBeVisible();
		await expect(panel(page, 'Active hosts')).toContainText('60');
		await expect(panel(page, 'Fullest circuits')).toContainText('S01 main');
		await expect(page.locator('[aria-busy="true"]')).toHaveCount(0);
		await accessible(page);
		await noSidewaysScroll(page);
		await page.goto('/dashboards/101');
		await expect(panel(page, 'Largest networks').getByRole('button').first()).toBeVisible();
		await expect(page.locator('[aria-busy="true"]')).toHaveCount(0);
		await accessible(page);
		await noSidewaysScroll(page);
	});

test('a dashboard opens with its own period, and asks each question once', async ({ page }) => {
	const asked = questions(page);
	await open(page, '/dashboards/100');
	await expect(page).toHaveURL(/[?&]t=24h/);
	await expect(panel(page, 'Busiest sites').getByRole('button', { name: /^S01/ })).toBeVisible();
	const own = asked.filter((q) => (q['group_by'] as string[] | undefined)?.[0] === 'near.site');
	for (const q of own) expect(q['time']).toEqual({ last: '24h' });
	const texts = own.map((q) => JSON.stringify(q));
	expect(new Set(texts).size).toBe(texts.length);
});

test('a selection from another page is stronger, and one click brings back its own', async ({
	page
}) => {
	await open(page, '/dashboards/100?is=site:102&t=6h');
	await expect(
		panel(page, 'Busiest sites').getByRole('button', { name: /^S02/, pressed: true })
	).toBeVisible();
	await expect(page).toHaveURL(/t=6h/);
	await page.getByRole('button', { name: 'Use its own selection' }).click();
	await expect(page).toHaveURL(/t=24h/);
	await expect(page).not.toHaveURL(/site/);
	await expect(page.getByRole('button', { name: 'Use its own selection' })).toHaveCount(0);
});

test('a link to the usual period stays what it was', async ({ page }) => {
	// The address of the usual period says nothing about time. "open" says that this was meant.
	await open(page, '/dashboards/100?open=1');
	await expect(panel(page, 'Busiest sites').getByRole('button', { name: /^S01/ })).toBeVisible();
	await expect(page).not.toHaveURL(/t=24h/);
	await expect(page.getByRole('button', { name: 'Today and yesterday' })).toBeVisible();
});

test('a click in one panel narrows the others, and its own rows stay', async ({ page }) => {
	const asked = questions(page);
	await open(page, '/dashboards/100');
	const sites = panel(page, 'Busiest sites');
	await sites.getByRole('button', { name: /^S02/ }).click();
	await expect(sites.getByRole('button', { name: /^S02/ })).toHaveAttribute('aria-pressed', 'true');
	await expect(sites.getByRole('button', { name: /^S01/ })).toBeVisible();
	await expect(page).toHaveURL(/is=site(:|%3A)102/);
	const term = { field: 'site', op: 'is', values: ['102'] };
	await expect
		.poll(() => asked.filter((q) => JSON.stringify(q['selection']).includes('"102"')).length)
		.toBeGreaterThan(4);
	// The panel about the Internet keeps its own term beside that of the page.
	expect(asked).toContainEqual(
		expect.objectContaining({
			kind: 'series',
			selection: [{ field: 'far.scope', values: ['internet'] }, term]
		})
	);
	// A row by site and application makes a term of each.
	await panel(page, 'Largest changes')
		.getByRole('button', { name: /^S03, Web browsing/ })
		.click();
	await expect(page).toHaveURL(/is=site(:|%3A)103/);
	await expect(page).toHaveURL(/is=app(:|%3A)/);
});

test('streams, cells and squares narrow by keyboard too', async ({ page }) => {
	await open(page, '/dashboards/101');
	const shares = panel(page, 'Share of each provider');
	await shares.getByRole('button', { name: 'Microsoft 365' }).focus();
	await page.keyboard.press('Enter');
	await expect(page).toHaveURL(/is=far.provider/);
	// What was cut is several values, and no term can say that.
	await shares.getByRole('button', { name: /more$/ }).press('Enter');
	await expect(page.getByText(/are several values/)).toBeVisible();
});

test('one panel fills the window, and Back shows all of them', async ({ page }) => {
	await open(page, '/dashboards/100');
	await panel(page, 'Traffic by application').getByRole('button', { name: /^Menu/ }).click();
	await page.getByRole('link', { name: 'Open at full size' }).click();
	await expect(panel(page, 'Busiest sites')).toHaveCount(0);
	const box = await panel(page, 'Traffic by application').boundingBox();
	expect(box?.height).toBeGreaterThan(600);
	await page.getByRole('button', { name: /^Show all/ }).click();
	await expect(panel(page, 'Busiest sites')).toBeVisible();
});

test('empty, failed and refused stay in their panels', async ({ page, context }) => {
	await open(page, '/dashboards/100', { scene: 'state=empty,only=query' });
	await expect(panel(page, 'Busiest sites')).toContainText('No traffic in this period.');
	await expect(panel(page, 'Average')).toContainText('0 bps in, 0 bps out');
	await accessible(page);
	await context.clearCookies();
	await open(page, '/dashboards/100', { scene: 'state=failed,only=query' });
	await expect(panel(page, 'Busiest sites').getByRole('alert')).toContainText('does not answer');
	await expect(panel(page, 'Fullest circuits')).toContainText('S01 main');
	await accessible(page);
	await open(page, '/dashboards/100', { scene: 'state=refused,only=listCircuitUse' });
	await expect(panel(page, 'Fullest circuits')).toContainText('can see this');
	await expect(panel(page, 'Busiest sites').getByRole('button', { name: /^S01/ })).toBeVisible();
});

test('loading keeps the panels in their places', async ({ page }) => {
	await open(page, '/dashboards/100', { scene: 'state=slow,only=query' });
	const sites = panel(page, 'Busiest sites');
	await expect(sites).toHaveAttribute('aria-busy', 'true');
	const before = await sites.boundingBox();
	await expect(sites.getByRole('button', { name: /^S01/ })).toBeVisible({ timeout: 10_000 });
	expect(await sites.boundingBox()).toEqual(before);
});

test('partial is said on the page and beside each number that it touches', async ({ page }) => {
	await open(page, '/dashboards/100', { scene: 'state=partial' });
	await expect(page.getByText(/s14-wan-r01 at S14 was silent from/)).toBeVisible();
	await expect(panel(page, 'Active hosts')).toContainText(
		'at least: a part of the data is missing'
	);
	await expect(panel(page, 'Average')).toContainText('Not sure');
	await expect(panel(page, 'Largest changes')).toContainText('Not sure');
	await accessible(page);
});

test('a panel that misses more than the page says so itself', async ({ page }) => {
	await page.route('**/api/v1/query', async (route) => {
		const response = await route.fetch();
		const json = (await response.json()) as { info: { coverage: object } };
		if ((route.request().postData() ?? '').includes('far.scope'))
			Object.assign(json.info.coverage, { status: 'incomplete', share: 0.8 });
		await route.fulfill({ response, json });
	});
	await open(page, '/dashboards/100');
	await expect(panel(page, 'Internet now')).toContainText('internet, 80.0% covered');
	await expect(panel(page, 'Busiest sites')).not.toContainText('covered');
});

test('the list says when it fails, and a dashboard that is not there leads back', async ({
	page
}) => {
	await open(page, '/dashboards', { scene: 'state=failed,only=listDashboards' });
	await expect(page.getByRole('alert')).toContainText('does not answer');
	await accessible(page);
	await page.goto('/dashboards/none');
	await expect(page.getByText('There is no such dashboard.')).toBeVisible();
});

test('a read-only account opens everything and changes nothing', async ({ page }) => {
	await open(page, '/dashboards', { scene: 'role=read-only' });
	await expect(page.getByRole('link', { name: 'Network today' })).toBeVisible();
	await expect(page.getByRole('link', { name: 'New dashboard' })).toHaveCount(0);
	await expect(page.getByRole('button', { name: 'Disabled ones' })).toHaveCount(0);
	await page.getByRole('button', { name: 'Menu: Network today' }).click();
	await expect(page.getByRole('button', { name: 'Save as a file' })).toBeVisible();
	await expect(page.getByRole('link', { name: 'Make a copy' })).toHaveCount(0);
	await page.goto('/dashboards/100');
	await panel(page, 'Busiest sites').getByRole('button', { name: /^Menu/ }).click();
	await expect(page.getByRole('button', { name: 'Copy as picture' })).toBeVisible();
	await expect(page.getByRole('button', { name: 'Add to dashboard' })).toHaveCount(0);
	for (const path of ['/dashboards/new', '/dashboards/100/edit']) {
		await page.goto(path);
		await expect(
			page.getByText('Only operators and admins can make and change dashboards.')
		).toBeVisible();
	}
	await accessible(page);
});
