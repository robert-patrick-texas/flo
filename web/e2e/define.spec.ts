/** The pages of definitions: who may do what, and that nothing is saved before its effect was shown. */
import { expect, test, type Page, type Route } from '@playwright/test';
import { accessible, noSidewaysScroll, open } from './open.ts';

const PAGES = {
	labels: 'Labels',
	groups: 'Groups',
	applications: 'Applications',
	tags: 'Tags',
	organizations: 'Organizations'
} as const;
const names = Object.keys(PAGES) as (keyof typeof PAGES)[];
const list = (page: Page, name: string) => page.getByRole('region', { name, exact: true }).first();
const form = (page: Page) => page.getByRole('complementary');
const button = (page: Page, name: string) => form(page).getByRole('button', { name, exact: true });

/** Every change that the page sends, as "PUT /labels/101 dry". */
function changes(page: Page): string[] {
	const sent: string[] = [];
	page.on('request', (r) => {
		const url = new URL(r.url());
		const path = url.pathname.replace('/api/v1', '');
		if (r.method() === 'GET' || /^\/(query|page-views|search)/.test(path)) return;
		sent.push(`${r.method()} ${path}${url.searchParams.has('dry_run') ? ' dry' : ''}`);
	});
	return sent;
}
/** Changes one answer on its way to the page. */
const alter = <T extends object>(
	page: Page,
	path: string | RegExp,
	change: (json: T, route: Route) => object,
	method = 'GET'
) =>
	page.route(path, async (route) => {
		if (route.request().method() !== method) return route.fallback();
		const response = await route.fetch();
		await route.fulfill({ response, json: change((await response.json()) as T, route) });
	});
const problem = (route: Route, status: number, json: object) =>
	route.fulfill({
		status,
		contentType: 'application/problem+json',
		body: JSON.stringify({ status, title: 'It did not work.', next: 'Look again.', ...json })
	});

for (const name of names)
	for (const [theme, width] of [
		['light', 1440],
		['dark', 768],
		['federal', 390],
		['darkcb', 1440]
	] as const)
		test(`${name} in ${theme} at ${width}`, async ({ page }) => {
			await open(page, `/${name}`, { theme, width });
			await expect(page.getByRole('heading', { level: 1 })).toContainText(PAGES[name]);
			await expect(list(page, PAGES[name]).getByRole('table')).toBeVisible();
			await expect(page.locator('[aria-busy="true"]')).toHaveCount(0);
			await noSidewaysScroll(page);
			await accessible(page);
			await list(page, PAGES[name]).getByRole('link').first().click();
			await expect(button(page, 'Check')).toBeVisible();
			await form(page).getByText('Versions').click();
			await expect(form(page).getByText('Version 2', { exact: true })).toBeVisible();
			await noSidewaysScroll(page);
			await accessible(page);
		});

for (const name of names)
	test(`the five states of ${name}`, async ({ page, context }) => {
		const operation = {
			labels: 'listLabels',
			groups: 'listGroups',
			applications: 'listCategories',
			tags: 'listTags',
			organizations: 'listOrganizations'
		}[name];
		const see = async (state: string): Promise<void> => {
			await context.clearCookies();
			await page.goto('about:blank');
			await open(page, `/${name}`, { scene: `state=${state},only=${operation}` });
		};
		const panel = list(page, PAGES[name]);
		await see('empty');
		await expect(panel).toContainText('yet. Make the first one.');
		await accessible(page);
		await see('failed');
		await expect(panel.getByRole('alert')).toContainText('does not answer');
		await see('refused');
		await expect(panel).toContainText('Only people who are signed in can see this.');
		await see('slow');
		await expect(panel).toHaveAttribute('aria-busy', 'true');
		await expect(panel.getByText('Loading')).toBeAttached();
		await context.clearCookies();
		await page.goto('about:blank');
		await open(page, `/${name}`, { scene: 'state=partial' });
		await expect(panel.getByRole('table')).toBeVisible();
		if (['groups', 'applications', 'organizations'].includes(name))
			await expect(page.getByText(/s14-wan-r01 at S14 was silent from/)).toBeVisible();
	});

test('each role sees what it may do', async ({ page, context }) => {
	for (const role of ['read-only', 'operator', 'admin'] as const)
		for (const name of names) {
			await context.clearCookies();
			await page.goto('about:blank');
			await open(page, `/${name}#101`, { scene: `role=${role}` });
			const may = role === 'admin' || (role === 'operator' && name !== 'organizations');
			await expect(form(page).getByText('Versions')).toBeVisible();
			const about = `${role} on ${name}`;
			await expect(button(page, 'Check'), about).toHaveCount(may ? 1 : 0);
			await expect(button(page, 'Disable'), about).toHaveCount(may ? 1 : 0);
			await expect(page.getByRole('link', { name: /^New / }), about).toHaveCount(may ? 1 : 0);
			// The groups of the mock come with flo, and nobody deletes those.
			const deletes = role === 'admin' && name !== 'groups';
			await expect(button(page, 'Delete'), about).toHaveCount(deletes ? 1 : 0);
			if (name === 'labels' || name === 'organizations') {
				await expect(page.getByRole('button', { name: 'Export CSV' })).toBeVisible();
				await expect(page.getByRole('button', { name: 'Import CSV' })).toHaveCount(may ? 1 : 0);
			}
		}
	// A read-only account cannot open the form by its address either.
	await context.clearCookies();
	await page.goto('about:blank');
	await open(page, '/labels#new', { scene: 'role=read-only' });
	await expect(list(page, 'Labels').getByRole('table')).toBeVisible();
	await expect(form(page)).toHaveCount(0);
});

test('a change is checked, shown, and then saved, and only what was checked', async ({ page }) => {
	const sent = changes(page);
	await open(page, '/labels#101');
	const ranges = form(page).getByLabel('Ranges, one on each line');
	await expect(button(page, 'Check')).toBeDisabled();
	await ranges.fill('192.0.2.133/26\n198.51.100.0/24');
	await expect(form(page)).toContainText('Did you mean 192.0.2.128/26?');
	await button(page, 'Check').click();
	await expect(ranges).toBeFocused();
	expect(sent).toEqual([]);
	await button(page, 'Take what flo suggests').click();
	await expect(ranges).toHaveValue('192.0.2.128/26\n198.51.100.0/24');
	// The second press of a double click is not a yes, and neither is a key that is held.
	await form(page).getByLabel('Name').focus();
	await page.keyboard.down('Enter');
	await expect(button(page, 'Save')).toBeVisible();
	await page.keyboard.down('Enter');
	await page.keyboard.up('Enter');
	await button(page, 'Save').hover();
	await page.mouse.down({ clickCount: 2 });
	await page.mouse.up({ clickCount: 2 });
	const effect = form(page).getByRole('region', { name: 'What it does' });
	await expect(effect).toContainText('added: 198.51.100.0/24');
	await expect(effect).toContainText('removed: 2001:db8:42:7::/64');
	await expect(effect).toContainText('81.2 GB, 1.2% of all');
	await expect(button(page, 'Save')).toBeVisible();
	expect(sent).toEqual(['PUT /labels/101 dry']);
	await accessible(page);
	await ranges.fill('192.0.2.128/26');
	await expect(effect).toHaveCount(0);
	await button(page, 'Check').click();
	await button(page, 'Save').click();
	await expect(page.getByText('Contractors is saved.')).toBeVisible();
	expect(sent).toEqual(['PUT /labels/101 dry', 'PUT /labels/101 dry', 'PUT /labels/101']);
	// The focus goes back to the row that opened the form.
	await expect(form(page)).toHaveCount(0);
	await expect(page.locator('main a[href="#101"]')).toBeFocused();
});

test('what is not known is said, and a second yes is asked for', async ({ page }) => {
	await alter(
		page,
		/\/labels\/101\?/,
		(json) => ({
			...json,
			bytes_day: null,
			share_day: null,
			needs_approval: 'It holds half of the network.'
		}),
		'PUT'
	);
	await open(page, '/labels#101');
	await form(page).getByLabel('Name').fill('Guests');
	await button(page, 'Check').click();
	const effect = form(page).getByRole('region', { name: 'What it does' });
	await expect(effect).toContainText('Traffic of the past day that it touches not known');
	await expect(effect).toContainText('Contractors → Guests');
	await expect(button(page, 'Save')).toBeDisabled();
	await effect.getByLabel('Yes, do it').check();
	await expect(button(page, 'Save')).toBeEnabled();
});

test('a mistake stands beside its field, and goes when the text changes', async ({ page }) => {
	await page.route(/\/labels\/101\?/, (route) =>
		problem(route, 409, {
			code: 'taken',
			title: 'A range belongs to one label.',
			fields: [{ field: 'ranges', message: '192.0.2.0/24 belongs to the label Voice' }]
		})
	);
	await open(page, '/labels#101');
	const ranges = form(page).getByLabel('Ranges, one on each line');
	await ranges.fill('192.0.2.0/24');
	await button(page, 'Check').click();
	await expect(ranges).toBeFocused();
	await expect(ranges).toHaveAttribute('aria-invalid', 'true');
	await expect(form(page)).toContainText('belongs to the label Voice');
	await accessible(page);
	await ranges.fill('192.0.2.0/25');
	await expect(form(page)).not.toContainText('belongs to the label Voice');
});

test('when someone was faster, what was typed stays and meets the newest version', async ({
	page
}) => {
	const revisions: (string | null)[] = [];
	await page.route(/\/labels\/101(\?|$)/, async (route) => {
		const url = new URL(route.request().url());
		if (route.request().method() === 'PUT') {
			revisions.push(url.searchParams.get('revision'));
			if (revisions.length === 1)
				return problem(route, 409, {
					code: 'wrong_revision',
					title: 'Someone changed this label while you worked on it.'
				});
			return route.fallback();
		}
		const response = await route.fetch();
		const json = (await response.json()) as object;
		const newer = revisions.length > 0 ? { revision: 9, ranges: ['192.0.2.64/26'] } : {};
		await route.fulfill({ response, json: { ...json, ...newer } });
	});
	await open(page, '/labels#101');
	await form(page).getByLabel('Name').fill('Guests');
	await button(page, 'Check').click();
	await expect(form(page).getByRole('alert')).toContainText('Someone changed this label');
	await button(page, 'Keep my change, on the newest version').click();
	await expect(form(page).getByRole('alert')).toHaveCount(0);
	await expect(form(page).getByLabel('Name')).toHaveValue('Guests');
	await button(page, 'Check').click();
	// The other person's change would go: the page says so before it saves.
	await expect(form(page)).toContainText('removed: 192.0.2.64/26');
	expect(revisions).toEqual(['3', '9']);
});

test('a change that is not saved is not lost', async ({ page }) => {
	await open(page, '/labels');
	await page.getByRole('link', { name: 'Contractors', exact: true }).click();
	const name = form(page).getByLabel('Name');
	await name.fill('Guests');
	const dialog = page.getByRole('dialog', { name: 'Your change is not saved' });
	for (const go of [
		() => page.goBack(),
		() => page.getByRole('link', { name: 'Voice', exact: true }).click(),
		() => page.getByRole('link', { name: 'Data quality' }).click()
	]) {
		await go();
		await dialog.getByRole('button', { name: 'Go back to the form' }).click();
		await expect(name).toHaveValue('Guests');
		await expect(page).toHaveURL(/\/labels#101$/);
	}
	await page.getByRole('link', { name: 'Voice', exact: true }).click();
	await dialog.getByRole('button', { name: 'Leave it' }).click();
	await expect(name).toHaveValue('Voice');
});
