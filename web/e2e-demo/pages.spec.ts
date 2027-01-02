/**
 * M3: every page of docs/design/screens.md opens on the demo network in three themes, with real answers. And each name on each page
 * opens the thing that it names.
 */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { HOUR as DAY, pilot, signIn, watch } from '../e2e-server/open.ts';
import { admin, everybody } from '../e2e-server/pages.ts';

type Schema = components['schemas'];
const THEMES = ['light', 'darkcb', 'federal'] as const;
const SHOTS = 'test-results/demo-shots';

const get = <T>(page: Page, path: string): Promise<T> =>
	page.evaluate(async (at) => {
		const headers = { Authorization: `Bearer ${localStorage.getItem('flo.session')}` };
		return (await (await fetch('/api/v1' + at, { headers })).json()) as unknown;
	}, path) as Promise<T>;
const post = <T>(page: Page, path: string, body: unknown): Promise<T> =>
	page.evaluate(
		async ([at, text]) => {
			const headers = {
				'Content-Type': 'application/json',
				Authorization: `Bearer ${localStorage.getItem('flo.session')}`
			};
			return (await (
				await fetch('/api/v1' + at, { method: 'POST', headers, body: text ?? '' })
			).json()) as unknown;
		},
		[path, JSON.stringify(body)] as const
	) as Promise<T>;

/** The pages about one thing. What they are about is what the story of the demo has: S03, its line, and the host that sends too much. */
async function things(page: Page): Promise<string[]> {
	const first = async (list: string): Promise<string> => {
		const { items } = await get<{ items: { id: number }[] }>(page, list);
		expect(items.length, list).toBeGreaterThan(0);
		return String(items[0]?.id);
	};
	const site = await first('/sites?find=S03');
	const router = await first(`/routers?site=${site}`);
	const line = await first(`/interfaces?router=${router}&role=wan`);
	const boards = await get<Schema['DashboardList']>(page, '/dashboards?limit=1000');
	const kept = await post<Schema['Investigation']>(page, '/investigations', {
		title: 'S03 sends too much',
		open: true,
		ticket: 'INC-1234',
		note: 'One host fills the circuit.'
	});
	return [
		`/sites/${site}`,
		`/routers/${router}`,
		`/interfaces/${line}`,
		`/apps/${await first('/categories?find=Backup')}`,
		`/hosts/${pilot.busy}`,
		`/servers/${pilot.busy}`,
		`/enterprise-servers/${await first('/enterprise-servers?find=Payroll')}`,
		`/investigations/${kept.id}`,
		`/investigations/${kept.id}/print`,
		...boards.items.filter((d) => d.builtin).map((d) => `/dashboards/${d.id}`),
		`/wall/${boards.items.find((d) => d.key === 'network-today')?.id}`
	];
}

const at = (path: string): string => path + (path.includes('?') ? '&' : '?') + DAY;

/** Opens a page and waits for all of its answers. No part of it failed, and none says that it is not there yet. The test goes on after a fault. */
async function whole(page: Page, path: string, { wrong, quiet }: ReturnType<typeof watch>) {
	await page.goto(at(path));
	await expect(page.getByRole('heading').first(), path).toBeVisible();
	await quiet();
	await expect(page, path).not.toHaveURL(/\/login/);
	expect.soft(wrong.splice(0), path).toEqual([]);
	await expect.soft(page.getByRole('alert'), path).toHaveCount(0, { timeout: 1000 });
	await expect
		.soft(page.locator('body'), path)
		.not.toContainText(/not built|NaN|undefined/, { timeout: 1000 });
}

// The longest one comes first, because the tests run side by side.

/** The pages that a name opens, and how the address of one looks. */
const KINDS =
	/^\/(sites|routers|interfaces|apps|dashboards|investigations)\/\d+|^\/(labels|groups|tags|organizations)#\d+/;

test('each name opens the page of its thing', async ({ page }) => {
	test.setTimeout(1_200_000);
	const seen = watch(page);
	await signIn(page, '/explore?' + DAY);
	const found = new Map<string, { name: string; on: string }>();
	const from = [...everybody, ...admin, ...(await things(page))].filter((p) => !p.includes('wall'));
	for (const path of from) {
		await whole(page, path, seen);
		const links = await page.locator('main a[href]').evaluateAll((all) =>
			all.map((a) => ({
				href: a.getAttribute('href') ?? '',
				name: a.textContent?.trim().replaceAll(/\s+/g, ' ') ?? ''
			}))
		);
		const count = new Map<string, number>();
		for (const { href, name } of links) {
			const kind = KINDS.exec(href)?.slice(1).find(Boolean);
			const key = href.replace(/\?[^#]*/, '');
			const had = count.get(kind ?? '') ?? 0;
			// Three of each kind from each page: a list can have thousands.
			// "Back" says where somebody came from, and names nothing.
			if (!kind || !name || name === 'Back' || found.has(key) || had >= 3) continue;
			count.set(kind, had + 1);
			found.set(key, { name, on: path });
		}
	}
	const kinds = new Set([...found.keys()].map((k) => k.split(/[/#]/)[1]));
	console.log(`${found.size} names of ${[...kinds].join(', ')}`);
	for (const kind of ['sites', 'routers', 'interfaces', 'apps', 'dashboards', 'organizations'])
		expect([...kinds], 'some page names one').toContain(kind);
	for (const [href, { name, on }] of found) {
		const what = `"${name}" on ${on} opens ${href}`;
		await page.goto(href.includes('#') ? href.replace('#', `?${DAY}#`) : at(href));
		await expect(page.getByRole('heading', { level: 1 }), what).toBeVisible();
		await seen.quiet();
		expect.soft(seen.wrong.splice(0), what).toEqual([]);
		// A link can say more than the name, such as a rate beside it, and the arrow of a row says "Open S03". What counts is the first word.
		const word = name.replace(/^Open /, '').split(/[ ,:]/)[0] ?? name;
		await expect.soft(page.locator('main'), what).toContainText(word, { timeout: 5000 });
	}
});

for (const theme of THEMES)
	test(`every page in ${theme}`, async ({ page }) => {
		await page.addInitScript((name) => localStorage.setItem('flo.theme', name), theme);
		const seen = watch(page);
		await signIn(page, '/explore?' + DAY);
		await expect(page.locator('header').getByText('Demo network')).toBeVisible();
		const all = [...everybody, ...admin, '/welcome', '/investigations', ...(await things(page))];
		for (const path of all) {
			await whole(page, path, seen);
			await expect(page.locator('html'), path).toHaveAttribute('data-theme', theme);
			const name = path.replace(/^\//, '').replaceAll(/[^a-z0-9]+/gi, '-');
			await page.screenshot({ path: `${SHOTS}/${theme}/${name}.png`, fullPage: true });
		}
	});

test('a host opens its page from every list of hosts', async ({ page }) => {
	const seen = watch(page);
	await signIn(page, '/explore?' + DAY);
	for (const path of [
		'/explore/conversations',
		'/explore/records',
		'/insight/security?view=hosts',
		'/insight/security?view=new',
		`/servers/${pilot.busy}`
	]) {
		await whole(page, path, seen);
		const host = page.locator('main button[title*="Open its page"]').first();
		await expect(host, path).toBeVisible();
		const title = (await host.getAttribute('title')) ?? '';
		const address = /([\d.]+|[\da-f:]+)\. Open its page/.exec(title)?.[1] ?? 'no address';
		await host.click();
		await expect(page, path).toHaveURL(/\/(hosts|servers)\?/);
		await expect(page.locator('main'), path).toContainText(address);
		await seen.quiet();
		expect(seen.wrong, path).toEqual([]);
	}
});
