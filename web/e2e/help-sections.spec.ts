/**
 * The help says what stands on each page. This opens each page, takes the titles that stand on it, and compares them with the texts in
 * src/lib/help/pages. A section without a line fails, and so does a line without a section, a section that shows only after a step that
 * the help does not say, and a name in quotes or a word that the page does not have.
 */
import { expect, test, type Page } from '@playwright/test';
import { readdirSync, readFileSync } from 'node:fs';
import type { components } from '../src/lib/api/schema.d.ts';
import { PAGES as MENU } from '../src/lib/frame/pages.ts';
import { lineFor, plain, sectionAt, type Help } from '../src/lib/help/texts.ts';
import { remember as boards } from './boards.ts';
import { capacity } from './capacity.ts';
import { imports } from './imports.ts';
import { everyLook, investigation, remember as cases } from './investigations.ts';
import { changes, facts, open, quiet } from './open.ts';

const PAGES = new URL('../src/lib/help/pages/', import.meta.url);
const files = await Promise.all(
	readdirSync(PAGES).map((f) => import(new URL(f, PAGES).href) as Promise<{ default: Help[] }>)
);
const ALL = files.flatMap((f) => f.default);

const OUTSIDE = '203.0.113.49';
/**
 * Where a route is opened, when it is not at its own address or needs several to show all of its sections. The first one is the page as it
 * opens. Another one with the same path is that page after a step. Five at most: each holds a stream open, and a browser opens six to one server.
 */
const AT: Record<string, readonly string[]> = {
	'/admin/addresses': ['/admin/addresses', '/admin/addresses?show=entries'],
	'/admin/conflicts': ['/admin/conflicts', '/admin/conflicts?seen=1'],
	'/admin/imports/[id]': ['/admin/imports/12', '/admin/imports/13'],
	'/admin/jobs': ['/admin/jobs', '/admin/jobs?kind=host-names'],
	'/admin/places': ['/admin/places', '/admin/places?show=regions', '/admin/places?show=locations'],
	'/admin/routers': ['/admin/routers', '/admin/routers?step=ignored'],
	'/admin/routers/[id]': ['/admin/routers/305'],
	'/admin/settings': [
		'/admin/settings',
		'/admin/settings?show=options',
		'/admin/settings?show=limits',
		'/admin/settings?show=links'
	],
	'/alerts': ['/alerts', '/alerts?view=earlier', '/alerts?view=rules', '/alerts?view=messages'],
	'/applications': ['/applications', '/applications#101'],
	'/apps/[id]': ['/apps/106'],
	'/dashboards/[id]': ['/dashboards/100'],
	'/dashboards/[id]/edit': ['/dashboards/200/edit'],
	'/enterprise-servers/[id]': ['/enterprise-servers/101'],
	'/explore': ['/explore', '/explore?is=far.scope:internet'],
	'/explore/address': [
		'/explore/address?is=host:192.0.2.77',
		'/explore/address?is=near.host:192.0.2.77&is=far.host:198.51.100.14',
		`/explore/address?is=host:${OUTSIDE}`
	],
	'/explore/heatmap': ['/explore/heatmap', '/explore/heatmap?rows=near.site&cols=hour'],
	'/explore/line': ['/explore/line?is=interface:501', '/explore/line?is=circuit:1'],
	'/explore/sankey': ['/explore/sankey', '/explore/sankey?via=data_center'],
	'/groups': ['/groups', '/groups#101'],
	'/help/[...page]': ['/help/insight/capacity'],
	'/hosts/[address]': ['/hosts/192.0.2.77', `/hosts/${OUTSIDE}`],
	'/insight/capacity': ['/insight/capacity', '/insight/capacity?is=circuit:1'],
	'/insight/path': ['/insight/path', '/insight/path?is=site:101&is=far.site:201'],
	'/insight/relationships': [
		'/insight/relationships',
		'/insight/relationships?view=regions',
		'/insight/relationships?is=site:101&is=far.site:102',
		'/insight/relationships?view=hosts',
		'/insight/relationships?view=hosts&is=host:192.0.2.77&is=far.host:198.51.100.14'
	],
	'/insight/security': [
		'/insight/security',
		'/insight/security?verdict=through',
		'/insight/security?view=ranges',
		'/insight/security?view=patterns'
	],
	'/insight/tunnels': ['/insight/tunnels', '/insight/tunnels?connection=105'],
	'/interfaces/[id]': ['/interfaces/501', '/interfaces/502'],
	'/investigations/[id]': ['/investigations/200'],
	'/investigations/[id]/print': ['/investigations/200/print'],
	'/labels': ['/labels', '/labels#101'],
	'/organizations': ['/organizations', '/organizations#101'],
	'/routers/[id]': ['/routers/301'],
	'/servers/[address]': ['/servers/192.0.2.77'],
	'/sites/[id]': ['/sites/101'],
	'/tags': ['/tags', '/tags#101'],
	'/wall/[id]': ['/wall/100', '/wall/101']
};
/** A page with an address of its own that a person gets to by a step: a choice on the first one. */
const CHOSEN = new Set(['/servers/192.0.2.77', '/enterprise-servers/101', `/hosts/${OUTSIDE}`]);
/** A step that has no address of its own: the button to click there. */
const CLICK: Record<string, string> = { '/admin/routers?step=ignored': 'Show ignored' };
/** Some panels show only for an address on the Internet. */
const outside = (page: Page) => facts(page, `/explain/address/${OUTSIDE}`, { scope: 'internet' });
const cased = async (page: Page) =>
	cases(page, investigation({ pins: (await everyLook(page)).slice(0, 2) }));
/** What a page needs so that all of its sections are there. */
const BEFORE: Record<string, (page: Page) => Promise<unknown>> = {
	'/admin/imports/[id]': imports,
	'/dashboards/[id]/edit': boards,
	'/explore/address': outside,
	'/hosts/[address]': outside,
	'/insight/capacity': capacity,
	'/interfaces/[id]': (page) =>
		changes<components['schemas']['InterfacePage']>(
			page,
			'/interfaces/502/page',
			(a) => (a.from_counters = false)
		),
	'/investigations/[id]': cased,
	'/investigations/[id]/print': cased
};
/** Sections that have no title of their own on the page, and what they are there. */
const UNTITLED: Record<string, string> = {
	Headline: 'main h1',
	'Started by': 'main table:has(caption:text-is("Who started what"))',
	Figures: 'main .tiles',
	State: 'main .tiles',
	'Each dashboard': 'main li.t-panel',
	'Each investigation': 'main li.t-panel'
};
/** A section is one panel of a page. These are several, and what they can be: any other title that fits has no line of its own. */
const SEVERAL: Record<string, RegExp> = {
	'<Each panel>': /./,
	'<Each chart>': /./,
	'<Each other field>':
		/^(Who started it|Site|Organization|Label|Other end: provider|Traffic group|Application|Protocol)$/,
	// The parts of one help say themselves what they are.
	'<Each part of the menu>': new RegExp(
		`^(${MENU.map((p) => p.name).join('|')}|Not in the menu|On this page|What you can do|Words)$`
	),
	'<The address>': /^[\d.:a-f]+$/,
	'Hosts: <each end>': /./
};
/** Names in quotes that a page shows only at times, and the source that has them. */
const AT_TIMES: Record<string, string> = {
	'See what it changes': 'lib/admin/Ranking.svelte',
	'Not sure': 'lib/explore/CompareView.svelte',
	'not known': 'routes/insight/security/Scatter.svelte',
	'Show the ways': 'lib/explore/WaysPanel.svelte',
	Mostly: 'lib/explore/siteWays.ts',
	'Its place is a guess': 'routes/insight/path/Way.svelte',
	'Only this way': 'routes/insight/path/Way.svelte',
	'Mostly this way': 'routes/insight/path/Way.svelte',
	'Not seen at a firewall': 'routes/insight/path/Way.svelte',
	'Show again': 'lib/admin/Senders.svelte',
	'Pin to an investigation': 'lib/frame/actions.ts',
	'No fault': 'routes/quality/Unknown.svelte'
};
const inSource = (name: string): boolean => {
	const file = AT_TIMES[name];
	return !!file && readFileSync(new URL(`../src/${file}`, import.meta.url), 'utf8').includes(name);
};
/** A word that is longer in the help, because it means another thing elsewhere. An admin sees every word: some stand only in a form. */
const SHORTER: Record<string, string> = { 'Role of an interface': 'Role' };
const ROLES = ['read-only', 'operator', 'admin'] as const;

/** The names of the panels and of the other named sections, and each title that stands in none of them. */
const titlesOf = (page: Page): Promise<string[]> =>
	page.evaluate(() =>
		[...document.querySelectorAll('main :is(section[aria-label], h2)')]
			.filter((e) => e.checkVisibility() && !e.closest('dialog'))
			.filter((e) => !e.parentElement?.closest('section[aria-label]'))
			.map((e) => (e.getAttribute('aria-label') ?? e.textContent ?? '').trim())
	);
/** All that a person can read on a page, also in a choice and as the name of a button. */
const wordsOf = (page: Page): Promise<string> =>
	page.evaluate(() =>
		[...document.querySelectorAll('*')]
			.flatMap((e) => [e.getAttribute('aria-label'), e.getAttribute('placeholder')])
			.concat(document.body.textContent)
			.join('\n')
	);
const quotedIn = (text: string | undefined): string[] =>
	[...(text ?? '').matchAll(/"([^"]+)"/g)].map((m) => m[1] ?? '');

for (const help of ALL)
	for (const role of help.routes[0].startsWith('/admin') ? (['admin'] as const) : ROLES)
		test(`${help.routes[0]}: the help has each section, for ${role}`, async ({ context }) => {
			const addresses = help.routes.flatMap((r) => (AT[r] ?? [r]).map((at) => [r, at] as const));
			// One after the other: they share one clock.
			const pages: Page[] = [];
			for (const [route, at] of addresses) {
				const page = await context.newPage();
				await BEFORE[route]?.(page);
				await open(page, at, { scene: `role=${role}` });
				const step = CLICK[at];
				if (step) await page.getByRole('button', { name: step }).click();
				pages.push(page);
			}
			const may = (least: (typeof ROLES)[number]): boolean =>
				ROLES.indexOf(role) >= ROLES.indexOf(least);
			const sections = help.sections.filter((s) => may(s.role ?? 'read-only'));
			/** Whether each section stands on one of these pages. */
			const seen = async (on: Page[]): Promise<boolean[]> => {
				const titles = (await Promise.all(on.map(titlesOf))).flat();
				const places = new Set(titles.map((t) => sectionAt(sections, t)));
				return Promise.all(
					sections.map(async ({ title }, i) => {
						const part = UNTITLED[title];
						if (!part) return places.has(i);
						const there = on.map((p) => p.locator(part).first().isVisible());
						return (await Promise.all(there)).includes(true);
					})
				);
			};
			const named = (on: boolean[]): string[] =>
				sections.filter((_, i) => on[i]).map((s) => plain(s.title));
			await expect
				.poll(
					async () => named((await seen(pages)).map((there) => !there)),
					'lines of the help without a section on the page'
				)
				.toEqual([]);
			for (const page of pages) {
				await quiet(page);
				const titles = await titlesOf(page);
				const places = titles.map((t) => sectionAt(sections, t));
				expect(
					titles.filter((t, i) => {
						const at = places[i] ?? -1;
						const several = SEVERAL[sections[at]?.title ?? ''];
						return (
							at < 0 || (several ? !several.test(t) : places.indexOf(at) !== places.lastIndexOf(at))
						);
					}),
					'sections on the page without a line of their own in the help'
				).toEqual([]);
				expect(places, `the order of ${titles.join(', ')}`).toEqual(
					places.toSorted((a, b) => a - b)
				);
			}

			const pathOf = (i: number): string => addresses[i]?.[1].replace(/[?#].*/, '') ?? '';
			const asItOpens = pages.filter(
				(_, i) => i === 0 || (pathOf(i) !== pathOf(i - 1) && !CHOSEN.has(pathOf(i)))
			);
			const atOnce = await seen(asItOpens);
			const steps = sections.map((s) => lineFor(s.first, may));
			expect
				.soft(named(steps.map((s) => s !== undefined)), 'sections with a step before them')
				.toEqual(named(atOnce.map((there) => !there)));
			const said = [
				...sections.flatMap((s) => [s.line, s.shows, s.read, s.do]),
				...help.can.map((c) => lineFor(c, may))
			].flatMap(quotedIn);
			const [first, all] = await Promise.all(
				[asItOpens, pages].map(async (on) => (await Promise.all(on.map(wordsOf))).join('\n'))
			);
			expect
				.soft(
					[
						...steps.flatMap(quotedIn).filter((name) => !first?.includes(name)),
						...said.filter((name) => !all?.includes(name) && !inSource(name))
					],
					'names in quotes that the page does not have'
				)
				.toEqual([]);
			const shown = all?.toLowerCase();
			const words = role === 'admin' ? help.words : [];
			expect
				.soft(
					words.filter((word) => !shown?.includes((SHORTER[word] ?? word).toLowerCase())),
					'words that the help explains and the page does not have'
				)
				.toEqual([]);
		});
