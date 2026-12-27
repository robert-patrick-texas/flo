/** Changes that cross each other: a slow answer, a second click, another person, and a selection that is stored as text. */
import { expect, test, type Page } from '@playwright/test';
import { board, panel, remember, text } from './boards.ts';
import { open } from './open.ts';

const parse = '**/api/v1/search/parse';
const inText = {
	focus: { time: { last: '24h' }, search: 'site:S01' },
	panels: [text('p1', 'One')]
};
/** Holds each change of a dashboard until the test lets it go. */
async function held(page: Page): Promise<() => void> {
	let go = (): void => undefined;
	const wait = new Promise<void>((done) => (go = done));
	await page.route('**/api/v1/dashboards/200?*', async (route) => {
		if (route.request().method() === 'PUT') await wait;
		await route.fallback();
	});
	return go;
}
const save = (page: Page) => page.getByRole('button', { name: 'Save', exact: true }).click();
const pages = (page: Page) => page.getByRole('navigation', { name: 'Pages' });

test('nothing changes while a dashboard is saved', async ({ page }) => {
	const store = await remember(page);
	const go = await held(page);
	await open(page, '/dashboards/200/edit');
	await page.getByLabel('Name').fill('One');
	await save(page);
	await expect(page.getByRole('button', { name: 'Saving' })).toBeVisible();
	await page.getByLabel('Name').click({ force: true });
	await page.keyboard.type(' and two');
	await page.locator('[data-panel="p1"]').getByText('Remove').click({ force: true });
	await expect(page.locator('[data-panel]')).toHaveCount(3);
	go();
	await expect(page.getByRole('heading', { name: 'One', exact: true })).toBeVisible();
	expect(store.boards[0]).toMatchObject({ name: 'One' });
});

test('a save that ends late pulls nobody back', async ({ page }) => {
	const store = await remember(page);
	const go = await held(page);
	await open(page, '/dashboards/200/edit');
	await page.getByLabel('Name').fill('One');
	await save(page);
	await pages(page).getByRole('link', { name: 'Dashboards' }).click();
	await page.getByRole('button', { name: 'Leave' }).click();
	await expect(page).toHaveURL(/\/dashboards(\?|$)/);
	go();
	await expect(page.getByText('One is saved.')).toBeVisible();
	await expect(page).toHaveURL(/\/dashboards(\?|$)/);
	expect(store.saved).toHaveLength(1);
});

test('a dashboard that opens slowly pulls nobody back', async ({ page }) => {
	await remember(page, board({ content: inText }));
	let go = (): void => undefined;
	const wait = new Promise<void>((done) => (go = done));
	await page.route(parse, async (route) => {
		await wait;
		await route.fallback();
	});
	await open(page, '/dashboards/200');
	const read = page.waitForResponse(parse);
	await pages(page).getByRole('link', { name: 'Dashboards' }).click();
	await expect(page.getByRole('link', { name: 'New dashboard' })).toBeVisible();
	go();
	await read;
	// The page has had its turn when it answers a click.
	const mine = page.getByRole('button', { name: 'Mine', exact: true });
	await mine.click();
	await expect(mine).toHaveAttribute('aria-pressed', 'true');
	await expect(page).toHaveURL(/\/dashboards(\?|$)/);
});

test('a selection that is stored as text is shown, used and taken away', async ({ page }) => {
	const query = {
		view: 'counted',
		kind: 'total',
		time: { last: '24h' },
		search: 'app:backup'
	} as const;
	const number = {
		id: 'p2',
		title: 'Backup',
		visual: 'number',
		width: 6,
		height: 2,
		query
	} as const;
	const store = await remember(
		page,
		board({ content: { ...inText, panels: [...inText.panels, number] } })
	);
	await open(page, '/dashboards/200');
	await expect(page).toHaveURL(/is=site(:|%3A)101/);
	await expect(page.getByRole('button', { name: 'Use its own selection' })).toHaveCount(0);
	await page.goto('/dashboards/200/edit');
	await expect(page).toHaveURL(/is=site(:|%3A)101/);
	await expect(page.getByText('Opens with: site:S01, last 24 hours.')).toBeVisible();
	await expect(page.getByRole('button', { name: 'Open with what is selected now' })).toHaveCount(0);
	await page.getByRole('button', { name: 'Change Backup' }).click();
	await page.getByRole('button', { name: 'Remove the text app:backup' }).click();
	await save(page);
	await expect(page).toHaveURL(/\/dashboards\/200\?/);
	expect(store.saved[0]?.body.content.panels[1]?.query).not.toHaveProperty('search');
	expect(store.saved[0]?.body.content.focus.search).toBe('site:S01');
});

const first = {
	revision: 2,
	at: '2026-12-19T14:00:00Z',
	by: 'Example Two',
	content: {
		name: 'Old name',
		shared: true,
		enabled: true,
		content: {
			focus: { time: { last: '1h' }, selection: [{ field: 'site', values: ['101'] }] },
			panels: [text('p1', 'Only one')]
		}
	}
};

test('an earlier version opens with its own selection, and is what a copy and a file take', async ({
	page
}) => {
	const store = await remember(page);
	store.history = [first];
	await open(page, '/dashboards/200');
	await page.getByRole('button', { name: 'Menu: Night shift' }).click();
	await page.getByRole('button', { name: 'Earlier versions' }).click();
	await page.getByRole('button', { name: /^Look at it/ }).click();
	await expect(panel(page, 'Only one')).toBeVisible();
	await expect(page).toHaveURL(/is=site(:|%3A)101.*t=1h/);
	await page.getByRole('button', { name: 'Menu: Night shift' }).click();
	const download = page.waitForEvent('download');
	await page.getByRole('button', { name: 'Save as a file' }).click();
	expect((await download).suggestedFilename()).toBe('flo-old-name.json');
	await page.keyboard.press('Escape');
	await page.getByRole('button', { name: 'Show the one in use' }).click();
	await expect(page).toHaveURL(/t=6h/);
	await expect(page).not.toHaveURL(/site|version/);
	await page.goto('/dashboards/200?version=2&open=1');
	await expect(page.getByRole('button', { name: 'Use its own selection' })).toBeVisible();
	await page.getByRole('link', { name: 'Make a copy' }).click();
	await expect(page.getByLabel('Name')).toHaveValue('Old name (copy)');
	await expect(page.locator('[data-panel]')).toHaveCount(1);
});

test('a read-only account hears that a link was to an earlier version', async ({ page }) => {
	await remember(page);
	await open(page, '/dashboards/200?open=1&version=2', { scene: 'role=read-only' });
	await expect(page.getByRole('status').filter({ hasText: 'Not version 2.' })).toBeVisible();
	await expect(panel(page, 'First')).toBeVisible();
});

test('a second click is no second change', async ({ page }) => {
	const store = await remember(page, board({ enabled: false }));
	store.history = [first];
	await open(page, '/dashboards/200');
	await page.getByRole('button', { name: 'Enable' }).dblclick();
	await expect(page.getByText('Night shift is enabled again.')).toBeVisible();
	await page.goto('/dashboards/200?open=1&version=2');
	await page.getByRole('button', { name: 'Put it back' }).dblclick();
	await expect(page.getByText('Version 2 is in use again.')).toBeVisible();
	await expect(page.getByText('Someone changed this dashboard.')).toHaveCount(0);
	expect(store.saved).toHaveLength(2);
});

test('saving over a newer one keeps what this person did not touch', async ({ page }) => {
	const store = await remember(page);
	await open(page, '/dashboards/200/edit');
	await expect(page.locator('[data-panel]')).toHaveCount(3);
	store.boards[0] = board({ revision: 7, enabled: false, shared: false });
	await page.getByLabel('Name').fill('Mine');
	await save(page);
	await expect(page.getByRole('dialog')).toContainText('It is disabled now, and stays so.');
	await page.getByRole('button', { name: 'Save mine over it' }).click();
	await expect(page.getByRole('heading', { name: 'Mine' })).toBeVisible();
	expect(store.saved[0]?.body).toMatchObject({ name: 'Mine', enabled: false, shared: false });
});

test('a mistake in a panel names it, and the form of that panel opens', async ({ page }) => {
	await remember(page);
	await page.route('**/api/v1/dashboards/200?*', (route) =>
		route.request().method() === 'PUT'
			? route.fulfill({
					status: 422,
					contentType: 'application/problem+json',
					json: {
						code: 'bad_value',
						status: 422,
						title: 'Not saved.',
						next: 'Change it.',
						fields: [{ field: 'content.panels.2.id', message: 'is missing' }]
					}
				})
			: route.fallback()
	);
	await open(page, '/dashboards/200/edit');
	await save(page);
	await expect(page.getByRole('alert')).toContainText('Panel 3, Sites: is missing');
	await expect(page.getByRole('complementary', { name: 'Change Sites' })).toBeVisible();
	await expect(page.getByRole('button', { name: 'Save', exact: true })).toBeFocused();
});

test('an operator cannot take the dashboard of another person from everyone', async ({ page }) => {
	await remember(page, board({ mine: false, owner: 'Example Two' }));
	await open(page, '/dashboards/200/edit', { scene: 'role=operator' });
	await expect(page.getByRole('checkbox', { name: /^Shared/ })).toBeDisabled();
});

test('a file with a period that nobody can read is refused, and the page stays', async ({
	page
}) => {
	await remember(page);
	await open(page, '/dashboards');
	const content = { focus: { time: { last: 5 } }, panels: [] };
	await page.getByLabel('File of a dashboard').setInputFiles({
		name: 'bad.json',
		mimeType: 'application/json',
		buffer: Buffer.from(JSON.stringify({ kind: 'flo-dashboard', format: 1, name: 'A', content }))
	});
	await expect(page.getByText(/bad.json is no dashboard of flo. Its selection/)).toBeVisible();
	await expect(page.getByRole('link', { name: 'Night shift' })).toBeVisible();
});

test('a chart keeps the term of its own panel, and a full dashboard takes no more', async ({
	page
}) => {
	const store = await remember(page);
	const add = async (): Promise<void> => {
		await panel(page, 'Internet now').getByRole('button', { name: /^Menu/ }).click();
		await page.getByRole('button', { name: 'Add to dashboard' }).click();
		await page.getByRole('dialog').getByRole('button', { name: 'Add' }).click();
	};
	await open(page, '/dashboards/100?is=far.scope:internet');
	await add();
	await expect(page.getByText('Internet now is on Night shift.')).toBeVisible();
	expect(store.saved[0]?.body.content.panels[3]?.query?.selection).toEqual([
		{ field: 'far.scope', values: ['internet'] }
	]);
	const { content } = board();
	const panels = Array.from({ length: 40 }, (_, i) => text(`p${i + 1}`, `Text ${i + 1}`));
	store.boards[0] = board({ revision: 9, content: { ...content, panels } });
	await add();
	await expect(page.getByRole('dialog')).toContainText('has 40 panels, and no more fit');
	expect(store.saved).toHaveLength(1);
});
