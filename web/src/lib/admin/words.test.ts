import { readdirSync, readFileSync } from 'node:fs';
import { beforeEach, expect, test } from 'vitest';
import { at, setZone } from '../time.ts';
import { recounts } from './again.svelte.ts';
import {
	spaceFor,
	listOf,
	lines,
	milliseconds,
	pairs,
	KINDS_AUDIT,
	perSecond,
	protocolName,
	rateOf,
	rateText,
	shareIn,
	size,
	touches,
	VERSIONS_WHOLE,
	whoSays
} from './words.ts';

beforeEach(() => setZone('America/New_York'));

test('a rate is what people write, and never a guess', () => {
	expect(rateOf('100M')).toBe(100e6);
	expect(rateOf(' 1.5 Gbps ')).toBe(1.5e9);
	expect(rateOf('2500000')).toBe(2_500_000);
	expect(rateOf('1T')).toBe(1e12);
	expect(rateOf('100 mbps')).toBe(100e6);
	expect(rateOf('100 Mbit/s')).toBe(100e6);
	for (const bad of ['', 'fast', '1,5G', '10 GB', '-1G', '1G 2G', '100 MB/s', '100MBps'])
		expect(rateOf(bad), bad).toBeNull();
	for (const rate of [64_000, 100e6, 1.544e6, 1e9, 10e9, 999])
		expect(rateOf(rateText(rate))).toBe(rate);
});

test('traffic that is not known is not called none', () => {
	expect(touches({ bytes_day: null, share_day: null })).toBe(
		'How much traffic it touches is not known.'
	);
	expect(touches({ bytes_day: 0, share_day: 0 })).toBe('It touches no traffic of the past day.');
	expect(touches({ bytes_day: 1.2e12, share_day: 0.034 })).toBe(
		'It touches 1.20 TB of the past day, 3.4% of all counted traffic.'
	);
	expect(touches({ bytes_day: 1.2e12, share_day: null })).toBe(
		'It touches 1.20 TB of the past day.'
	);
});

test('the number of records is that of the chosen interfaces, and the words say that others can change too', () => {
	expect(recounts(1200)).toMatch(
		/^1,200 stored records of these interfaces would count in another way\. .*other routers .*elsewhere/
	);
	expect(recounts(1)).toMatch(/^1 stored record of these/);
});

test('name=value lines come back as they were, and a bad line has its number', () => {
	expect(pairs('view=default\n\n site_field = Site=Code ')).toEqual({
		map: { view: 'default', site_field: 'Site=Code' },
		bad: null
	});
	expect(pairs('view=default\nno sign').bad).toBe(2);
	expect(pairs('=x').bad).toBe(1);
	expect(pairs(lines({ a: 'b', c: 'd=e' })).map).toEqual({ a: 'b', c: 'd=e' });
});

test('figures of a machine', () => {
	expect(size(134_217_728)).toBe('128 MB');
	expect(size(0)).toBe('0 bytes');
	expect(size(1000)).toBe('1000 bytes');
	expect(size(1024)).toBe('1 KB');
	expect(size(107_374_182_400)).toBe('100 GB');
	expect(milliseconds(0)).toBe('Not measured');
	expect(milliseconds(210)).toBe('210 ms');
	expect(milliseconds(4100)).toBe('4.1 s');
	expect(perSecond(null)).toBe('no data');
	expect(perSecond(0.4)).toBe('0.4 a second');
	// A small router sends little, and that is not nothing.
	expect(perSecond(0.12, 'packets ')).toBe('0.1 packets a second');
	expect(perSecond(0.04, 'packets ')).toBe('under 0.1 packets a second');
	expect(perSecond(0)).toBe('0 a second');
	expect(at(null)).toBe('Never');
	expect(listOf('192.0.2.1, fe80::1\n\n2001:db8::1')).toEqual([
		'192.0.2.1',
		'fe80::1',
		'2001:db8::1'
	]);
});

test('the days until flo removes data early are whole, and 0 is no fault', () => {
	expect(spaceFor(1.3)).toMatchObject({ name: 'Space for', value: '1 day' });
	expect(spaceFor(0.4).value).toBe('Less than a day');
	expect(spaceFor(0)).toEqual({
		name: 'Space for',
		value: 'No more days',
		note: 'The limit of the disk is reached'
	});
	// The API gives null for data that does not grow, and while flod has measured the growth for less than a day: also in a flo of a year ago.
	expect(spaceFor(null)).toEqual({
		name: 'Space for',
		value: 'Not known',
		note: 'Known after a day of growth'
	});
});

test('a share of nothing is not known', () => {
	expect(shareIn({ coverage: null }, 0)).toBe('Not known');
	expect(shareIn({ coverage: 0.9 }, 0)).toBe('0%');
	expect(shareIn({ coverage: 0.9 }, 0.02)).toBe('2.0%');
});

test('a source is named once, and what another one says stands out, always in one order', () => {
	const csv = 'CSV and edits in flo';
	const all = { class: csv, organization: csv, function: csv, site: csv, scope: csv };
	expect(whoSays(all)).toBe(csv);
	expect(whoSays({ ...all, function: 'Infoblox', site: 'Infoblox' })).toBe(
		`${csv}; site, function: Infoblox`
	);
	expect(whoSays({})).toBe('');
});

test('the filter of the audit has every kind that the server writes', () => {
	const root = new URL('../../../../internal/', import.meta.url);
	const written = readdirSync(root, { recursive: true, encoding: 'utf8' })
		.filter((f) => f.endsWith('.go') && !f.endsWith('_test.go'))
		.flatMap((f) => {
			const text = readFileSync(new URL(f, root), 'utf8');
			// What is written by hand, and the lists of the settings with their kind.
			return [
				...text.matchAll(/\bEntry\{[^}]*\bKind: "([\w-]+)"/g),
				...text.matchAll(/&Set\[.*\bkind: "([\w-]+)"/g)
			].map((m) => m[1]);
		});
	expect(written).toContain('sender');
	expect(written).toContain('label');
	expect(written).toContain('audit');
	const known = KINDS_AUDIT.map((k) => k.value);
	expect([...new Set(written)].filter((k) => !known.includes(k ?? ''))).toEqual([]);
});

test('a protocol without a name says that its number is one', () => {
	expect(protocolName(47)).toBe('GRE');
	expect(protocolName(253)).toBe('protocol 253');
});

test('the page says as many versions for Go back as flo keeps whole', () => {
	const go = new URL('../../../../internal/settings/publish.go', import.meta.url);
	expect(readFileSync(go, 'utf8')).toContain(`const versionsWhole = ${VERSIONS_WHOLE}\n`);
});
