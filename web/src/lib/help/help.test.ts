import { readdirSync, readFileSync, existsSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { ABOUT, hasAbout } from './about.ts';
import { ALL, byMenu, byStep, canFor, found, helpAt, pathOf, sectionOf } from './all.ts';
import { TERMS, tipOf, tipOfHead } from './terms.ts';
import { fits, lineFor, sectionAt, type Help } from './texts.ts';
import { toolLinks } from './tools.ts';

const here = new URL('../../routes', import.meta.url).pathname;
const guide = new URL('../../../../docs/guide/', import.meta.url).pathname;
const routes = readdirSync(here, { recursive: true, encoding: 'utf8' })
	.filter((f) => f.endsWith('+page.svelte'))
	.map((f) => '/' + f.replace(/\/?\+page\.svelte$/, ''));
/** Pages for one moment only: nobody needs help there. */
const WITHOUT = ['/', '/login', '/parts', '/s'];

const count = (text: string): number => text.split(/\s+/).filter(Boolean).length;
const longest = (text: string): number => Math.max(...text.split(/[.:?] /).map(count));
const everything = () => true;
const reader = (role: string): boolean => role === 'read-only';

describe('the help of a page', () => {
	it('is there for every page, once', () => {
		expect(routes.length).toBeGreaterThan(20);
		const without = (r: string): boolean =>
			WITHOUT.some((w) => r === w || (r.startsWith(`${w}/`) && w !== '/'));
		const told = ALL.flatMap((h) => h.routes);
		expect(told.toSorted()).toEqual(routes.filter((r) => !without(r)).toSorted());
		expect(new Set(ALL.map(pathOf)).size).toBe(ALL.length);
	});
	it('is short', () => {
		for (const h of ALL) {
			expect(h.can.length, h.title).toBeLessThanOrEqual(4);
			expect(h.sections.length, h.title).toBeGreaterThan(0);
			for (const text of [
				h.what,
				...canFor(h, everything),
				...h.sections.flatMap((s) => [s.line, `${lineFor(s.first, everything) ?? ''} to see`])
			])
				expect(longest(text), text).toBeLessThanOrEqual(20);
			for (const s of h.sections.filter((x) => x.shows))
				expect(count(`${s.shows} ${s.read} ${s.do}`), s.title).toBeLessThanOrEqual(60);
		}
		for (const [name, tip] of Object.entries(TERMS)) {
			expect(count(tip), name).toBeLessThanOrEqual(12);
			expect(tip.toLowerCase(), name).not.toBe(name.toLowerCase());
		}
	});
	it('leads to a page of the guide', () => {
		for (const h of ALL) expect(existsSync(`${guide}${h.guide}.md`), h.guide).toBe(true);
	});
	it('has a ? for each section with three parts, and about.ts names them all', () => {
		const wanted: Record<string, string[]> = {};
		for (const h of ALL) {
			const titles = h.sections.filter((s) => s.shows).map((s) => s.title);
			if (titles.length > 0) for (const r of h.routes) wanted[r] = titles;
		}
		expect(ABOUT).toEqual(wanted);
		// The same panel can stand on two pages, and has one text.
		expect(new Set(Object.values(ABOUT).flat()).size).toBeLessThanOrEqual(25);
		expect(hasAbout('/insight/capacity', 'Is this usual?')).toBe(true);
		expect(hasAbout('/insight/capacity', 'Main and backup')).toBe(false);
		expect(hasAbout('/explore', 'Is this usual?')).toBe(false);
		expect(hasAbout(null, 'Is this usual?')).toBe(false);
	});
	it('finds a section by its title, also where a part of it changes', () => {
		const capacity = helpAt('/insight/capacity');
		expect(sectionOf(capacity, 'S14 main over time')?.title).toBe('<A circuit> over time');
		expect(sectionOf(capacity, 'Hosts that S14 talks to')?.title).toBe(
			'Hosts that <its site> talks to'
		);
		expect(sectionOf(capacity, 'Made up')).toBeUndefined();
		expect(fits('<Each chart>', 'Anything')).toBe(true);
		expect(fits('<Site> by <hour>', 'By hour and weekday')).toBe(false);
		expect(fits('Is this usual?', 'Is this usua')).toBe(false);
		expect(hasAbout('/insight/security', 'Contacts: Got through')).toBe(true);
		const some = ['Hosts', '<The address>', 'Hosts at <a site>'].map((title) => ({
			title,
			line: ''
		}));
		expect(['Hosts', '192.0.2.77', 'Hosts at S14'].map((t) => sectionAt(some, t))).toEqual([
			0, 1, 2
		]);
		expect(sectionAt(some.slice(0, 1), '192.0.2.77')).toBe(-1);
		expect(fits('<A circuit> over time', ' over time')).toBe(false);
	});
	it('is in the order of the menus, and leaves out what a person cannot open', () => {
		const names = byMenu(everything).map((g) => g.name);
		expect(names.slice(0, 3)).toEqual(['Explore', 'Dashboards', 'Insight']);
		expect(names.slice(-2)).toEqual(['Admin', 'Not in the menu']);
		expect(
			byMenu(everything)
				.flatMap((g) => g.pages)
				.map(pathOf)
				.toSorted()
		).toEqual(ALL.map(pathOf).toSorted());
		const insight = byMenu(everything)[2]?.pages.map((h) => h.title);
		expect(insight?.slice(0, 2)).toEqual(['Internet and cloud', 'Relationships']);
		expect(insight?.indexOf('Capacity')).toBeLessThan(insight?.indexOf('Path') ?? 0);
		const admin = byMenu(everything).find((g) => g.name === 'Admin');
		expect(admin?.pages[0]?.title).toBe('Collector health');
		expect(admin?.pages.at(-1)?.title).toBe('Dashboards of everyone');
		expect(byMenu((role) => role !== 'admin').map((g) => g.name)).not.toContain('Admin');
	});
	it('is found by each word of it, with the sections that have them', () => {
		const capacity = helpAt('/insight/capacity') as Help;
		expect(found(capacity, ' Backup  carries ', everything)?.map((s) => s.title)).toEqual([
			'Main and backup'
		]);
		expect(found(capacity, 'made-up-word', everything)).toBeNull();
		expect(found(capacity, ' ', everything)).toEqual([]);
		const secret = {
			...capacity,
			sections: [{ title: 'Keys', line: 'For admins.', role: 'admin' }]
		} as const;
		expect(found(secret, 'keys', everything)).toHaveLength(1);
		expect(found(secret, 'keys', reader)).toBeNull();
	});
	it('says what a person can do in this role, and no more', () => {
		const security = helpAt('/insight/security') as Help;
		expect(canFor(security, everything)).toContain(
			'Watch a range. flo then looks for earlier contact too.'
		);
		expect(canFor(security, reader)).toEqual([
			'Look at the conversations before you act. Unusual is not wrong.'
		]);
		expect(found(security, 'watch range', everything)).not.toBeNull();
		expect(found(security, 'watch range', reader)).toBeNull();
	});
	it('offers a reader nothing that stands in the menu of an admin', () => {
		for (const h of ALL.filter((x) => !x.routes[0].startsWith('/admin')))
			for (const line of canFor(h, reader)) expect(line, h.title).not.toMatch(/^As an|Admin, /);
		expect(canFor(helpAt('/insight/tunnels') as Help, reader)).toHaveLength(1);
		expect(canFor(helpAt('/insight/tunnels') as Help, everything)).toHaveLength(3);
	});
	it('says which step shows a section, and to a reader no button that only others have', () => {
		const security = helpAt('/insight/security') as Help;
		const steps = (may: typeof reader) =>
			byStep(security, may).map((g) => [g.first, g.sections.length]);
		expect(steps(everything)).toEqual([
			[undefined, 2],
			['Click "Watched ranges"', 1],
			['Click "Unusual traffic"', 6]
		]);
		expect(steps(reader)).toEqual([[undefined, 6]]);
		expect(found(security, 'unusual traffic click', everything)).toHaveLength(6);
		expect(found(security, 'unusual traffic click', reader)).toBeNull();
	});
	it('says what looks like a fault and is none', () => {
		const quality = helpAt('/quality');
		const colors = sectionOf(quality, 'Coverage')?.read;
		for (const color of ['green', 'Amber', 'Red', 'Gray']) expect(colors).toContain(color);
		expect(sectionOf(quality, 'Unknown traffic')?.line).toContain('No fault');
		expect(tipOfHead('Counted')).toContain('0%');
		expect(canFor(helpAt('/admin/interfaces') as Help, everything).join()).not.toContain(
			'count nothing'
		);
	});
	it('says what a mark on a map means by its size', () => {
		const maps = ALL.flatMap((h) => h.sections.filter((s) => s.title === 'Sites and data centers'));
		expect(maps).toHaveLength(3);
		for (const { line } of maps)
			expect(line).toMatch(/larger dot is a busier site.*data center.*same size/);
	});
	it('explains the words of a page that say nothing by themselves', () => {
		const words = {
			'/quality': 'spool',
			'/admin': 'spool',
			'/hosts': 'class',
			'/explore/address': 'scope'
		};
		for (const [route, word] of Object.entries(words))
			expect(found(helpAt(route) as Help, word, everything), route).not.toBeNull();
		const contacts = sectionOf(helpAt('/insight/security'), 'Contacts')?.line;
		expect(contacts).toMatch(/block a threat.*watched range is allowed/);
	});
	it('has a tip for a head with an arrow, and none for a word that is no term', () => {
		expect(tipOfHead('↓ Over 80%')).toBe(TERMS['Over 80%']);
		expect(tipOfHead('Site')).toBeUndefined();
		expect(tipOf('toString')).toBeUndefined();
	});
	it('says how to put a dashboard on a wall', () => {
		for (const word of ['`/wall`', 'Admin, Tokens', 'A wall screen', '20 seconds', 'space bar'])
			expect(readFileSync(`${guide}dashboards.md`, 'utf8')).toContain(word);
	});
	it('shows each picture that the guide has', () => {
		for (const file of readdirSync(guide).filter((f) => f.endsWith('.md')))
			for (const [, picture] of readFileSync(guide + file, 'utf8').matchAll(
				/\]\((pictures\/[^)]+)\)/g
			))
				expect(existsSync(guide + picture), `${file}: ${picture}`).toBe(true);
	});
});

describe('links to the other tools', () => {
	const links = {
		vakr_router: 'https://vakr.example.com/devices?name={name}',
		vakr_interface: 'https://vakr.example.com/devices?name={name}&interface={interface}',
		hirdir_site: 'https://hirdir.example.com/sites/{code}'
	};
	it('fill in the name', () => {
		expect(toolLinks(links, { kind: 'router', name: 's01 & r01' })).toEqual([
			{ tool: 'vakr', href: 'https://vakr.example.com/devices?name=s01%20%26%20r01' }
		]);
		expect(
			toolLinks(links, { kind: 'interface', name: 'Te0/0/1', router: 's01-wan-r01' })[0]?.href
		).toBe('https://vakr.example.com/devices?name=s01-wan-r01&interface=Te0%2F0%2F1');
		expect(toolLinks(links, { kind: 'site', name: 'Site 1', code: 'S01' })).toEqual([
			{ tool: 'hirdir', href: 'https://hirdir.example.com/sites/S01' }
		]);
	});
	it('are not there without an address, and never run a script', () => {
		expect(toolLinks(undefined, { kind: 'router', name: 'a' })).toEqual([]);
		expect(
			toolLinks({ vakr_router: 'javascript:alert(1)' }, { kind: 'router', name: 'a' })
		).toEqual([]);
	});
});
