/**
 * Opens a page of the mock API as flo-api would serve it: with the content policy. Any script error, and anything that the
 * policy refuses, fails the test.
 */
import AxeBuilder from '@axe-core/playwright';
import { expect, type Page, type Request, type Route } from '@playwright/test';
import { readFileSync } from 'node:fs';
import type { components } from '../src/lib/api/schema.d.ts';

export const HOME = 'http://127.0.0.1:8480';
const hashes = (
	JSON.parse(readFileSync(new URL('../build/csp.json', import.meta.url), 'utf8')) as {
		script_hashes: string[];
	}
).script_hashes;
const POLICY = [
	"default-src 'self'",
	`script-src 'self' ${hashes.map((h) => `'${h}'`).join(' ')}`,
	"style-src 'self'",
	"img-src 'self' data:",
	"font-src 'self'",
	"connect-src 'self'",
	"object-src 'none'",
	"base-uri 'none'",
	"form-action 'self'",
	"frame-ancestors 'none'"
].join('; ');

export interface Scene {
	/** The scene of the mock API, such as "state=partial" or "role=operator". */
	scene?: string;
	theme?: string;
	width?: number;
}

/** A test can end while an answer is on its way. Nobody waits for it any more, so that is no mistake of the test. */
export const untilTheEnd =
	(handle: (route: Route) => Promise<void>) =>
	(route: Route): Promise<void> =>
		handle(route).catch((e: unknown) => {
			if (!/has been (disposed|closed)|context disposed|Test ended/i.test(String(e))) throw e;
		});

export async function open(
	page: Page,
	path: string,
	{ scene, theme, width }: Scene = {}
): Promise<void> {
	// The day of the mock API. A page says the year of a time only when it is not this one.
	await page.clock.setSystemTime('2026-12-26T15:00:40Z');
	if (width) await page.setViewportSize({ width, height: 900 });
	if (scene)
		await page
			.context()
			.addCookies([{ name: 'flo_mock', value: encodeURIComponent(scene), url: HOME }]);
	if (theme) await page.addInitScript((name) => localStorage.setItem('flo.theme', name), theme);
	await page.route(
		// Below a path, the mock sends the policy of that page itself.
		(url) => !/^\/(api|_app|themes|fonts|flo)\/|\.svg$/.test(url.pathname),
		untilTheEnd(async (route) => {
			const response = await route.fetch();
			await route.fulfill({
				response,
				headers: { ...response.headers(), 'content-security-policy': POLICY }
			});
		})
	);
	page.on('pageerror', (e) => {
		throw e;
	});
	page.on('console', (m) => {
		if (m.type() === 'error' && !m.text().startsWith('Failed to load resource'))
			throw new Error(`the console says: ${m.text()}`);
	});
	await page.goto(path);
}

export const panel = (page: Page, name: string) => page.getByRole('region', { name, exact: true });
/** The same where a table in the panel can have its name too: the panel comes first. */
export const block = (page: Page, name: string) => panel(page, name).first();
export const headline = (page: Page) => page.getByRole('heading', { level: 1 });
/** Waits until nothing loads any more. */
export const quiet = (page: Page) => expect(page.locator('[aria-busy="true"]')).toHaveCount(0);

type Schema = components['schemas'];
/** Refuses a request as flo-api does. */
export const problem = (route: Route, status: number, json: object) =>
	route.fulfill({
		status,
		contentType: 'application/problem+json',
		json: { status, title: 'It did not work.', next: 'Look again.', ...json }
	});
/** Gives a route of the API another answer, or a problem. */
export const says = (page: Page, path: string, json: object, status = 200) =>
	page.route(`**/api/v1${path}`, (route) =>
		status < 400 ? route.fulfill({ status, json }) : problem(route, status, json)
	);
/** Changes the answer of a route on its way to the page. */
export const changes = <T extends object>(
	page: Page,
	path: string,
	change: (answer: T, asked: Request) => void
) =>
	page.route(
		`**/api/v1${path}`,
		untilTheEnd(async (route) => {
			const response = await route.fetch();
			const json = (await response.json()) as T;
			change(json, route.request());
			await route.fulfill({ response, json });
		})
	);
/** Changes each answer about flows. */
export const answers = (page: Page, change: (a: Schema['Answer'], q: Schema['Query']) => void) =>
	changes<Schema['Answer']>(page, '/query', (a, asked) =>
		change(a, asked.postDataJSON() as Schema['Query'])
	);
/** Puts these facts in the place of those that the mock API gives. */
export const facts = (page: Page, path: string, some: object) =>
	changes(page, path, (json) => Object.assign(json, some));
/** The status with these facts. */
export const status = (page: Page, some: Partial<Schema['Status']>) => facts(page, '/status', some);

/** Every body that the page sends to a route. */
export function bodies<T>(page: Page, path: string): T[] {
	const all: T[] = [];
	page.on('request', (r) => {
		if (r.url().endsWith(`/api/v1${path}`)) all.push(r.postDataJSON() as T);
	});
	return all;
}

/** A line to GET /live that stays open. An answer of page.route would end, and the page asks all again after each break. */
export async function live(page: Page): Promise<(event: string, data?: object) => Promise<void>> {
	await page.addInitScript(() => {
		const usual = window.fetch;
		window.fetch = (asked, more) => {
			const { pathname } = new URL(asked instanceof Request ? asked.url : asked, location.href);
			if (!pathname.endsWith('/api/v1/live')) return usual(asked, more);
			const body = new ReadableStream({ start: (line) => void Object.assign(window, { line }) });
			return Promise.resolve(new Response(body));
		};
	});
	return (event, data = {}) =>
		page.evaluate(
			(text) => {
				const { line } = window as unknown as { line: ReadableStreamDefaultController };
				line.enqueue(new TextEncoder().encode(text));
			},
			`event: ${event}\ndata: ${JSON.stringify(data)}\n\n`
		);
}

/** WCAG 2.2, A and AA. */
export async function accessible(page: Page): Promise<void> {
	const found = await new AxeBuilder({ page })
		.withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa'])
		.analyze();
	expect(
		found.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`)
	).toEqual([]);
}

export async function noSidewaysScroll(page: Page): Promise<void> {
	expect(
		await page.evaluate(() => {
			const { scrollWidth, clientWidth } = document.documentElement;
			return scrollWidth - clientWidth;
		})
	).toBeLessThanOrEqual(0);
}
