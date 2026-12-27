/** The first page for an admin, the help behind the question mark, and the demo switch. */
import { expect, test, type Page } from '@playwright/test';
import { accessible, noSidewaysScroll, open } from './open.ts';

const NEEDED = ['places', 'ranges', 'routers', 'roles', 'flows'];
const step = (key: string, title: string, state: string, page = '/admin/places', count = 0) => ({
	key,
	title,
	state,
	needed: NEEDED.includes(key),
	page,
	count,
	detail: `What to know about ${title}.`
});
const EMPTY = [
	step('places', 'Sites', 'next'),
	step('ranges', 'Address ranges', 'later', '/admin/addresses'),
	step('routers', 'Routers', 'later', '/admin/routers'),
	step('roles', 'Roles of the interfaces', 'later', '/admin/interfaces'),
	step('flows', 'Flows', 'later', '/admin/routers'),
	step('people', 'People', 'done', '/admin/users', 2),
	step('links', 'Links to your other tools', 'later', '/admin/settings')
];
const READY = EMPTY.map((s) => ({ ...s, state: 'done' }));

async function given(page: Page, steps: object[], demo = false): Promise<void> {
	await page.route('**/api/v1/welcome', (r) => r.fulfill({ json: { steps, demo } }));
}
const headline = (page: Page) => page.getByRole('heading', { level: 1 });

for (const [theme, width] of [
	['light', 1440],
	['dark', 1920],
	['federal', 390],
	['darkcb', 768]
] as const)
	test(`welcome in ${theme} at ${width}`, async ({ page }) => {
		await given(page, EMPTY);
		await open(page, '/welcome', { theme, width });
		await expect(headline(page)).toHaveText('Welcome to flo');
		await expect(page.getByRole('link', { name: 'Sites', exact: true })).toHaveAttribute(
			'href',
			'/admin/places'
		);
		await noSidewaysScroll(page);
		await accessible(page);
	});

test('a flo that is ready says so, and a problem comes first', async ({ page }) => {
	await given(page, READY);
	await open(page, '/welcome');
	await expect(headline(page)).toHaveText('flo is ready');
	await page.unroute('**/api/v1/welcome');
	await given(
		page,
		READY.map((s) => (s.key === 'roles' ? { ...s, state: 'problem' } : s))
	);
	await page.reload();
	await expect(headline(page)).toHaveText('1 step to go');
	await expect(page.locator('.lead')).toHaveText('What to know about Roles of the interfaces.');
	await expect(page.getByText('Look at this')).toBeVisible();
});

test('the demo is shown on request, and an error stays on the page', async ({ page }) => {
	await given(page, READY);
	const problem = {
		code: 'not_possible',
		status: 422,
		title: 'There is no demo network yet.',
		next: 'On the server, run: sudo flo demo'
	};
	await page.route('**/api/v1/demo', (r) =>
		r.fulfill({ status: 422, contentType: 'application/problem+json', json: problem })
	);
	await open(page, '/welcome');
	await expect(page.getByText('First make it on the server, once: sudo flo demo')).toBeVisible();
	await page.getByRole('button', { name: 'Show the demo' }).click();
	await expect(page.getByRole('alert')).toContainText('sudo flo demo');
	const sent = page.waitForRequest('**/api/v1/demo');
	await page.unroute('**/api/v1/demo');
	await page.route('**/api/v1/demo', (r) => r.fulfill({ status: 204 }));
	await page.getByRole('button', { name: 'Show the demo' }).click();
	expect((await sent).postDataJSON()).toEqual({ enabled: true });
});

test('while the demo is shown, the page leads into it', async ({ page }) => {
	await given(page, EMPTY, true);
	await open(page, '/welcome', { width: 390 });
	await expect(page.getByRole('link', { name: 'Explore the demo' })).toHaveClass(/t-primary/);
	const demo = page.getByRole('region', { name: 'Demo network' });
	await expect(demo.getByRole('button', { name: 'Show my own network' })).toBeVisible();
	await expect(demo.getByRole('link')).toHaveCount(4);
	// Its page would show the demo, and what a person adds there goes with it.
	const own = page.getByRole('region', { name: /^What (flo needs|makes it better)$/ });
	await expect(own.getByText('What to know about Sites.')).toBeVisible();
	await expect(own.getByRole('link')).toHaveCount(0);
	await expect(page.locator('.lead')).toContainText('To do a step, press Show my own network');
	await noSidewaysScroll(page);
	await accessible(page);
	await demo.getByRole('link', { name: 'Security' }).click();
	await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
	await expect(page).toHaveURL(/\/insight\/security\?view=patterns/);
});

for (const role of ['operator', 'read-only'])
	test(`${role} sees no setup`, async ({ page }) => {
		await open(page, '/welcome', { scene: `role=${role}` });
		await expect(page.getByText('Only admins can see this.')).toBeVisible();
	});

test('when the list does not come, the page says why', async ({ page }) => {
	await page.route('**/api/v1/welcome', (r) => r.fulfill({ status: 500, json: {} }));
	await open(page, '/welcome');
	await expect(page.getByRole('alert').first()).toContainText('flo could not answer.');
	await expect(page.getByRole('button', { name: 'Show the demo' })).toBeVisible();
});
