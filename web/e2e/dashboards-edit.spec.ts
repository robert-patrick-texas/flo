/** Making and changing dashboards, by mouse and by keyboard. The API of these tests remembers what it was sent. */
import { expect, test, type Page } from '@playwright/test';
import { readFileSync } from 'node:fs';
import type { components } from '../src/lib/api/schema.d.ts';
import { accessible, noSidewaysScroll, open } from './open.ts';

type Dashboard = components['schemas']['Dashboard'];
type Input = components['schemas']['DashboardInput'];
interface Store {
	boards: Dashboard[];
	saved: { method: string; revision: string | null; body: Input }[];
	history: components['schemas']['Saved'][];
	/** The list waits for this. */
	slow?: Promise<void>;
}
const text = (id: string, title: string, width = 6): Input['content']['panels'][number] => ({
	id,
	title,
	visual: 'text',
	text: `About ${title}`,
	width,
	height: 2
});
const ranking: Input['content']['panels'][number] = {
	id: 'p3',
	title: 'Sites',
	visual: 'bars',
	width: 6,
	height: 4,
	query: {
		view: 'counted',
		kind: 'ranking',
		measure: 'bits_per_second',
		group_by: ['near.site'],
		time: { last: '24h' }
	}
};
const board = (more: Partial<Dashboard> = {}): Dashboard => ({
	id: 200,
	name: 'Night shift',
	shared: true,
	enabled: true,
	content: {
		focus: { time: { last: '6h' } },
		panels: [text('p1', 'First'), text('p2', 'Second'), ranking]
	},
	created_at: '2026-12-01T14:00:00Z',
	updated_at: '2026-12-20T14:00:00Z',
	updated_by: 'Example Operator',
	revision: 3,
	owner: 'Example Admin',
	mine: true,
	builtin: false,
	...more
});

/** Answers for one dashboard as flo-api does: with a revision that grows, and 409 for an old one. */
async function remember(page: Page, first = board()): Promise<Store> {
	const store: Store = { boards: [first], saved: [], history: [] };
	await page.route(/\/api\/v1\/(dashboards|history\/dashboard)(\/\d+)?(\?.*)?$/, async (route) => {
		const r = route.request();
		const url = new URL(r.url());
		const id = Number(/\/(\d+)$/.exec(url.pathname)?.[1] ?? 0);
		const at = store.boards.findIndex((b) => b.id === id);
		const old = store.boards[at];
		if (url.pathname.includes('/history/'))
			return route.fulfill({ json: { items: store.history, total: store.history.length } });
		if (r.method() === 'GET' && id === 0) {
			await store.slow;
			const response = await route.fetch();
			const list = (await response.json()) as { items: Dashboard[]; total: number };
			return route.fulfill({
				json: { items: [...store.boards, ...list.items], total: list.total + 1 }
			});
		}
		if (!old && id !== 0) return route.fallback();
		if (r.method() === 'GET') return route.fulfill({ json: old });
		const revision = url.searchParams.get('revision');
		if (old && revision !== String(old.revision))
			return route.fulfill({
				status: 409,
				contentType: 'application/problem+json',
				json: {
					code: 'conflict',
					status: 409,
					title: 'Someone changed this dashboard.',
					next: 'Open it again.'
				}
			});
		if (r.method() === 'DELETE') {
			store.boards.splice(at, 1);
			return route.fulfill({ status: 204 });
		}
		const body = r.postDataJSON() as Input;
		store.saved.push({ method: r.method(), revision, body });
		const now = { ...(old ?? board({ id: 201, revision: 0 })), ...body };
		now.revision++;
		if (old) store.boards[at] = now;
		else store.boards.push(now);
		return route.fulfill({ status: old ? 200 : 201, json: now });
	});
	return store;
}
const order = (page: Page): Promise<string[]> =>
	page
		.locator('[data-panel]')
		.evaluateAll((all) => all.map((e) => (e as HTMLElement).dataset['panel'] ?? ''));
const panel = (page: Page, name: string) => page.getByRole('region', { name, exact: true });

test('panels move, grow and go by keyboard, and the focus stays', async ({ page }) => {
	const store = await remember(page);
	await open(page, '/dashboards/200/edit');
	const handle = page.getByRole('button', { name: /^Move First, place/ });
	await handle.focus();
	await page.keyboard.press('ArrowRight');
	expect(await order(page)).toEqual(['p2', 'p1', 'p3']);
	await expect(handle).toBeFocused();
	await expect(handle).toHaveAccessibleName(/place 2 of 3/);
	await page.keyboard.press('ArrowDown');
	await page.keyboard.press('ArrowDown');
	expect(await order(page)).toEqual(['p2', 'p3', 'p1']);
	const corner = page.getByRole('button', { name: /^Size of First/ });
	await corner.focus();
	await page.keyboard.press('ArrowLeft');
	await page.keyboard.press('ArrowDown');
	await expect(corner).toHaveAccessibleName(/5 of 12 columns, 3 steps high/);
	await page.getByRole('button', { name: 'Remove Second' }).press('Enter');
	expect(await order(page)).toEqual(['p3', 'p1']);
	await page.getByRole('button', { name: 'Undo' }).press('Enter');
	expect(await order(page)).toEqual(['p2', 'p3', 'p1']);
	await accessible(page);
	await page.getByRole('button', { name: 'Save', exact: true }).press('Enter');
	await expect(page).toHaveURL(/\/dashboards\/200\?/);
	expect(store.saved).toHaveLength(1);
	expect(store.saved[0]?.revision).toBe('3');
	expect(store.saved[0]?.body.content.panels.map((p) => [p.id, p.width, p.height])).toEqual([
		['p2', 6, 2],
		['p3', 6, 4],
		['p1', 5, 3]
	]);
});

test('panels move and grow with the mouse, and Escape leaves all as it was', async ({ page }) => {
	await remember(page);
	await open(page, '/dashboards/200/edit');
	const handle = await page.getByRole('button', { name: /^Move First, place/ }).boundingBox();
	const target = await page.locator('[data-panel="p2"]').boundingBox();
	if (!handle || !target) throw new Error('nothing to drag');
	const drag = async (): Promise<void> => {
		await page.mouse.move(handle.x + 8, handle.y + 8);
		await page.mouse.down();
		await page.mouse.move(target.x + target.width * 0.8, target.y + 60, { steps: 6 });
	};
	await drag();
	await page.keyboard.press('Escape');
	await page.mouse.up();
	expect(await order(page)).toEqual(['p1', 'p2', 'p3']);
	await drag();
	await page.mouse.up();
	expect(await order(page)).toEqual(['p2', 'p1', 'p3']);

	const corner = await page.getByRole('button', { name: /^Size of Sites/ }).boundingBox();
	if (!corner) throw new Error('no corner');
	const rows = panel(page, 'Sites').getByRole('listitem');
	const before = await rows.count();
	await page.mouse.move(corner.x + 12, corner.y + 12);
	await page.mouse.down();
	await page.mouse.move(corner.x + 12 + 232, corner.y + 12 + 160, { steps: 6 });
	await page.mouse.up();
	await expect(page.getByRole('button', { name: /^Size of Sites/ })).toHaveAccessibleName(
		/8 of 12 columns, 6 steps high/
	);
	// More height is more rows.
	await expect.poll(() => rows.count()).toBeGreaterThan(before);
});

test('a dashboard from a template gets its panels, its form and its name', async ({ page }) => {
	const store = await remember(page);
	await open(page, '/dashboards/new');
	await expect(page.getByRole('link', { name: 'One router' })).toBeVisible();
	await accessible(page);
	await page.getByRole('link', { name: 'Empty' }).click();
	await expect(page.getByText('No panels yet.')).toBeVisible();
	await page.getByRole('button', { name: 'Add a panel' }).click();
	await page.getByRole('button', { name: 'Ranking' }).click();
	const form = page.getByRole('complementary');
	await form.getByLabel('Title').fill('Hosts by application');
	await expect(panel(page, 'Hosts by application')).toBeVisible();
	await form.getByLabel('By', { exact: true }).selectOption('Host');
	await form.getByLabel('And by').selectOption('Application');
	await expect(panel(page, 'Hosts by application')).toContainText(/s01-ws-010.example.com, /);
	await form.getByLabel('Measure').selectOption('Amount');
	await expect(panel(page, 'Hosts by application')).toContainText(/TB/);
	await accessible(page);
	await page.getByLabel('Name').fill('What hosts do');
	await page.getByRole('button', { name: 'Save', exact: true }).click();
	await expect(page).toHaveURL(/\/dashboards\/201\?/);
	await expect(page.getByRole('heading', { name: 'What hosts do' })).toBeVisible();
	const { body, method } = store.saved[0] ?? {};
	expect(method).toBe('POST');
	expect(body).toMatchObject({ name: 'What hosts do', shared: false, enabled: true });
	expect(body?.content.panels[0]).toMatchObject({
		visual: 'bars',
		query: { group_by: ['near.host', 'app'], measure: 'bytes' }
	});
});

test('a panel goes through every look, and each one draws', async ({ page }) => {
	await remember(page);
	await open(page, '/dashboards/200/edit');
	await page.getByRole('button', { name: 'Change Sites' }).click();
	const look = page.getByRole('complementary').getByLabel('Look');
	const names = await look.locator('option').allTextContents();
	expect(names.length).toBeGreaterThan(12);
	const sites = page.locator('[data-panel="p3"] .panel');
	for (const name of names) {
		await look.selectOption(name);
		await expect(sites).toHaveAttribute('aria-busy', 'false');
		await expect(sites.getByRole('alert')).toHaveCount(0);
		await expect(sites).not.toContainText('cannot draw');
	}
});

test('a panel can keep the selection of now, and the page does not change it', async ({ page }) => {
	const store = await remember(page);
	await open(page, '/dashboards/200/edit?is=app:106&t=7d');
	await page.getByRole('button', { name: 'Change Sites' }).click();
	const form = page.getByRole('complementary');
	await form.getByRole('checkbox', { name: 'Keeps its own selection and time' }).check();
	await form.getByRole('button', { name: 'Take selection and period of the page' }).click();
	await expect(form).toContainText('Period: Last 7 days');
	await expect(form.getByRole('listitem')).toContainText('Application');
	await page.getByRole('button', { name: 'Save', exact: true }).click();
	await expect(page).toHaveURL(/\/dashboards\/200\?/);
	expect(store.saved[0]?.body.content.panels[2]).toMatchObject({
		own_focus: true,
		query: { selection: [{ field: 'app', values: ['106'] }], time: { last: '7d' } }
	});
});

test('when someone was faster, nothing is lost', async ({ page }) => {
	const store = await remember(page);
	await open(page, '/dashboards/200/edit');
	const save = page.getByRole('button', { name: 'Save', exact: true });
	const mine = async (): Promise<void> => {
		await expect(page.locator('[data-panel]')).toHaveCount(3);
		await expect(save).toBeVisible();
		store.boards[0] = board({ revision: 7, name: 'Theirs', updated_by: 'Example Two' });
		await page.getByLabel('Name').fill('Mine');
		await save.click();
		await expect(page.getByRole('dialog')).toContainText('Example Two saved it on');
	};
	await mine();
	await accessible(page);
	await page.keyboard.press('Escape');
	await expect(page.getByLabel('Name')).toHaveValue('Mine');
	expect(store.saved).toHaveLength(0);
	await save.click();
	await page.getByRole('button', { name: 'Save mine over it' }).click();
	await expect(page.getByRole('heading', { name: 'Mine' })).toBeVisible();
	expect(store.saved[0]?.revision).toBe('7');

	await page.getByRole('link', { name: 'Change' }).click();
	await mine();
	await page.getByRole('button', { name: 'Save mine as a copy' }).click();
	await expect(page).toHaveURL(/\/dashboards\/201\?/);
	expect(store.boards.map((b) => b.name)).toEqual(['Theirs', 'Mine (copy)']);
});

test('leaving without saving asks first', async ({ page }) => {
	await remember(page);
	await open(page, '/dashboards/200/edit');
	await page.getByRole('link', { name: 'Cancel' }).click();
	await expect(page).toHaveURL(/\/dashboards\/200(\?|$)/);
	await page.getByRole('link', { name: 'Change' }).click();
	await page.getByRole('button', { name: 'Remove First' }).click();
	// A change of the selection is no leaving.
	await page.getByRole('button', { name: 'Inbound', exact: true }).click();
	await expect(page).toHaveURL(/dir=in/);
	await page
		.getByRole('navigation', { name: 'Pages' })
		.getByRole('link', { name: 'Dashboards' })
		.click();
	await expect(page.getByRole('dialog')).toContainText(
		'Your changes to Night shift are lost then.'
	);
	await page.getByRole('dialog').getByRole('button', { name: 'Cancel' }).click();
	await expect(page.locator('[data-panel]')).toHaveCount(2);
	await page.getByRole('link', { name: 'Cancel' }).click();
	await page.getByRole('button', { name: 'Leave' }).click();
	await expect(page.getByRole('heading', { name: 'Night shift' })).toBeVisible();
	await expect(page.locator('[data-panel]')).toHaveCount(3);
});

test('an earlier version is looked at first, and then put back', async ({ page }) => {
	const store = await remember(page);
	const { content } = board();
	store.history = [
		{
			revision: 3,
			at: '2026-12-20T14:00:00Z',
			by: 'Example Operator',
			content: { name: 'Night shift', shared: true, enabled: true, content }
		},
		{
			revision: 2,
			at: '2026-12-19T14:00:00Z',
			by: 'Example Two',
			content: {
				name: 'Night',
				shared: false,
				enabled: true,
				content: { ...content, panels: [text('p1', 'Only one')] }
			}
		},
		{
			revision: 1,
			at: '2026-12-18T14:00:00Z',
			by: 'Example Two',
			content: { name: 'Contractors', ranges: [] }
		}
	];
	await open(page, '/dashboards/200');
	await page.getByRole('button', { name: 'Menu: Night shift' }).click();
	await page.getByRole('button', { name: 'Earlier versions' }).click();
	const list = page.getByRole('dialog', { name: 'Versions' });
	await expect(list).toContainText('Version 3, in use now');
	await expect(list).toContainText('This page cannot read it');
	await accessible(page);
	await list.getByRole('button', { name: /^Look at it ?: version 2/ }).click();
	await expect(panel(page, 'Only one')).toBeVisible();
	await expect(page.getByRole('status').filter({ hasText: 'It is not in use.' })).toBeVisible();
	await page.getByRole('button', { name: 'Put it back' }).click();
	await expect(page.getByText('Version 2 is in use again.')).toBeVisible();
	await expect(page.getByRole('heading', { name: 'Night', exact: true })).toBeVisible();
	// It was personal then. Putting it back takes it from nobody.
	expect(store.saved[0]?.body).toMatchObject({ name: 'Night', shared: true, enabled: true });
});

test('sharing, disabling and deleting from the menu', async ({ page }) => {
	const store = await remember(page);
	await open(page, '/dashboards');
	const menu = page.getByRole('button', { name: 'Menu: Night shift' });
	const choose = async (name: string): Promise<void> => {
		await menu.click();
		await page.getByRole('button', { name, exact: true }).click();
	};
	await expect(menu).toBeVisible();
	// The next change does not wait for the list, which still has the revision before.
	let go = (): void => undefined;
	store.slow = new Promise((done) => (go = done));
	await choose('Stop sharing');
	await expect(page.getByText('Night shift is personal now.')).toBeVisible();
	await choose('Disable');
	await expect(page.getByText('Night shift is disabled.')).toBeVisible();
	expect(store.saved.map((s) => [s.revision, s.body.shared, s.body.enabled])).toEqual([
		['3', false, true],
		['4', false, false]
	]);
	go();
	await page.goto('/dashboards/200');
	await expect(page.getByText('Read-only accounts do not see it.')).toBeVisible();
	await page.getByRole('button', { name: 'Enable' }).click();
	await expect(page.getByText('Night shift is enabled again.')).toBeVisible();
	await choose('Delete');
	await expect(page.getByRole('dialog')).toContainText('Disable it instead');
	await page.getByRole('dialog').getByRole('button', { name: 'Delete' }).click();
	await expect(page).toHaveURL(/\/dashboards(\?|$)/);
	await expect(page.getByRole('link', { name: 'Night shift' })).toHaveCount(0);
});

test('an operator deletes nothing, and does not stop the sharing of another person', async ({
	page
}) => {
	await remember(page, board({ mine: false, owner: 'Example Two' }));
	await open(page, '/dashboards', { scene: 'role=operator' });
	await page.getByRole('button', { name: 'Menu: Night shift' }).click();
	await expect(page.getByRole('link', { name: 'Change' })).toBeVisible();
	await expect(page.getByRole('button', { name: 'Disable', exact: true })).toBeVisible();
	await expect(page.getByRole('button', { name: 'Delete' })).toHaveCount(0);
	await expect(page.getByRole('button', { name: 'Stop sharing' })).toHaveCount(0);
	// One that comes with flo is copied, and not changed.
	await page.goto('/dashboards/100/edit');
	await expect(page.getByText(/comes with flo and stays as it is/)).toBeVisible();
});

test('a dashboard goes into a file and comes back', async ({ page }) => {
	const store = await remember(page);
	await open(page, '/dashboards');
	await page.getByRole('button', { name: 'Menu: Night shift' }).click();
	const download = page.waitForEvent('download');
	await page.getByRole('button', { name: 'Save as a file' }).click();
	const file = await download;
	expect(file.suggestedFilename()).toBe('flo-night-shift.json');
	const path = await file.path();
	const choose = page.getByLabel('File of a dashboard');
	await choose.setInputFiles({
		name: 'other.json',
		mimeType: 'application/json',
		buffer: Buffer.from('{}')
	});
	await expect(page.getByText(/other.json is no dashboard of flo\./)).toBeVisible();
	await choose.setInputFiles({
		name: 'mine.json',
		mimeType: 'application/json',
		buffer: readFileSync(path)
	});
	await expect(page.getByLabel('Name')).toHaveValue('Night shift');
	await expect(page.locator('[data-panel]')).toHaveCount(3);
	await page.getByRole('button', { name: 'Save', exact: true }).click();
	await expect(page).toHaveURL(/\/dashboards\/201\?/);
	expect(store.saved[0]?.body.content).toEqual(board().content);
});

test('a chart joins another dashboard from its menu', async ({ page }) => {
	const store = await remember(page);
	await open(page, '/dashboards/100?is=site:102');
	await panel(page, 'Largest changes').getByRole('button', { name: /^Menu/ }).click();
	await page.getByRole('button', { name: 'Add to dashboard' }).click();
	const form = page.getByRole('dialog', { name: 'Add to dashboard' });
	await expect(form.getByLabel('Dashboard')).toHaveValue('200');
	await expect(form.getByLabel('Look')).toHaveValue('changed');
	await accessible(page);
	await form.getByRole('button', { name: 'Add' }).click();
	await page.getByRole('link', { name: 'Open it' }).click();
	await expect(panel(page, 'Largest changes')).toBeVisible();
	const added = store.saved[0]?.body.content.panels[3];
	expect(added).toMatchObject({
		id: 'p4',
		title: 'Largest changes',
		visual: 'table',
		query: { order: 'change' }
	});
	// It follows the new dashboard, so the site of the page stays behind.
	expect(added?.query?.selection).toEqual([]);
});

for (const [theme, width] of [
	['federal', 390],
	['dark-cb', 900]
] as const)
	test(`the editor in ${theme} at ${width}`, async ({ page }) => {
		await remember(page);
		await open(page, '/dashboards/200/edit', { theme, width });
		await page.getByRole('button', { name: 'Change Sites' }).click();
		await expect(page.getByRole('complementary').getByLabel('Columns')).toBeVisible();
		await accessible(page);
		await noSidewaysScroll(page);
		await page.getByRole('button', { name: 'Move First back' }).press('Enter');
		expect(await order(page)).toEqual(['p2', 'p1', 'p3']);
	});
