import { expect, test } from 'vitest';
import {
	around,
	counted,
	holds,
	meet,
	neighbors,
	net,
	pieces,
	readRanges,
	sought,
	span
} from './ranges.ts';

test('a range that does not start where it says gets the right one', () => {
	const one = readRanges('192.0.2.5/25');
	expect(one.mistake).toBe('192.0.2.5/25 does not start a range. Did you mean 192.0.2.0/25?');
	expect(one.better).toEqual(['192.0.2.0/25']);
	const six = readRanges('2001:db8:42:7::1/64\n192.0.2.0/24');
	expect(six.better).toEqual(['2001:db8:42:7::/64', '192.0.2.0/24']);
	expect(six.mistake).toContain('Did you mean 2001:db8:42:7::/64?');
});

test('a mistake that flo cannot put right has no better list', () => {
	const { mistake, better } = readRanges('192.0.2.5/25, 192.0.2.300');
	expect(mistake).toContain('1 more line is wrong.');
	expect(better).toBeUndefined();
	for (const bad of [
		'192.0.2.0/33',
		'192.0.02.1',
		'S01',
		'2001:db8::/129',
		'1::2::3',
		'192.0.2.0/24/8',
		'0.0.0.0/1'
	])
		expect(readRanges(bad).mistake, bad).toBeDefined();
});

test('single addresses, both kinds, and first to last are ranges too', () => {
	const read = readRanges(' 192.0.2.7\n\n2001:DB8::/32\n192.0.2.10 - 192.0.2.20\n192.0.2.7 ');
	expect(read).toEqual({ values: ['192.0.2.7', '2001:DB8::/32', '192.0.2.10-192.0.2.20'] });
	expect(readRanges('192.0.2.20-192.0.2.10').mistake).toContain('ends before it begins');
	expect(readRanges('192.0.2.20-2001:db8::1').mistake).toContain('mixes');
	expect(counted(read.values)).toBe('2 IPv4 and 1 IPv6 ranges');
	expect(counted(['192.0.2.0/24'])).toBe('1 IPv4 range');
});

test('IPv6 holds no IPv4, and an address is no range', () => {
	const [all, four] = [net('::/0'), net('192.0.2.1')];
	expect(all && four && holds(all, four)).toBe(false);
	expect(sought('2001:DB8::0:1')).toMatchObject({ text: '2001:db8::1', one: true });
	expect(sought('192.0.2.0/24')).toMatchObject({ text: '192.0.2.0/24', one: false });
	expect(sought('192.0.2')).toBeNull();
	expect(sought('ms-teams')).toBeNull();
});

test('the smallest range around an address decides', () => {
	const list = [
		{ range: '192.0.2.0/24', of: 'wide' },
		{ range: '192.0.2.64/26', of: 'small' },
		{ range: '198.51.100.0/24', of: 'other' }
	];
	const at = net('192.0.2.73');
	expect(at && around(at, list).holding.map((x) => x.of)).toEqual(['small', 'wide']);
	const wide = net('192.0.2.0/24');
	const found = wide && around(wide, list);
	expect(found?.holding.map((x) => x.of)).toEqual(['wide']);
	expect(found?.within.map((x) => x.of)).toEqual(['small']);
});

test('the same range, smaller ones inside, and larger ones around', () => {
	const others = [
		['192.0.2.0/24', 'Site'],
		['192.0.2.192/27', 'Voice'],
		['198.51.100.0/24', 'Other'],
		['2001:db8::/32', 'Site six']
	].flatMap(([range = '', of = '']) => {
		const n = net(range);
		return n ? [{ net: n, range, of }] : [];
	});
	expect(neighbors(['192.0.2.128/25', '198.51.100.0/24', '2001:db8:1::/48', 'x'], others)).toEqual({
		taken: [{ range: '198.51.100.0/24', of: 'Other' }],
		inside: ['Voice'],
		around: ['Site', 'Site six']
	});
	// 0.0.0.0/8 and ::/8 begin with the same number, and are not the same.
	expect(neighbors(['::/24'], others)).toEqual({ taken: [], inside: [], around: [] });
});

test('thousands of ranges take no time', () => {
	const many = Array.from({ length: 40_000 }, (_, i) => `198.18.${i % 256}.${i % 251}/32`);
	const others = many.flatMap((range) => {
		const n = net(range);
		return n ? [{ net: n, range, of: 'Many' }] : [];
	});
	const mine = Array.from({ length: 5000 }, (_, i) => `198.${18 + (i % 2)}.${i % 256}.0/24`);
	const began = performance.now();
	expect(neighbors(mine, others).inside).toEqual(['Many']);
	expect(performance.now() - began).toBeLessThan(2000);
});

test('a range with a dash is cut as the API cuts it', () => {
	const cut = (text: string): string[] => {
		const all = span(text);
		return all ? pieces(all).map((p) => `${p.kind}:${p.first & 255n}/${p.bits}`) : [];
	};
	expect(cut('192.0.2.128 - 192.0.2.191')).toEqual(['4:128/26']);
	expect(cut('192.0.2.10-192.0.2.20')).toEqual(['4:10/31', '4:12/30', '4:16/30', '4:20/32']);
	expect(cut('0.0.0.0-255.255.255.255')).toEqual(['4:0/0']);
	expect(cut('2001:db8::-2001:db8::ff')).toEqual(['6:0/120']);
	for (const bad of ['192.0.2.20-192.0.2.10', '192.0.2.1-2001:db8::1', 'a-b', '1-2-3'])
		expect(span(bad), bad).toBeNull();
	const [a, b] = [span('192.0.2.10-192.0.2.20'), span('192.0.2.16/28')];
	expect(a && b && meet(a, b)).toBe(true);
	const contractors = net('192.0.2.128/26');
	const others = contractors ? [{ net: contractors, range: '192.0.2.128/26', of: 'A' }] : [];
	expect(neighbors(['192.0.2.128-192.0.2.191'], others).taken).toHaveLength(1);
});

test('what is looked up is one range in its short form, or it says why not', () => {
	expect(sought('2001:DB8:42:7::/64')).toMatchObject({ text: '2001:db8:42:7::/64' });
	expect(sought('192.0.2.128-192.0.2.191')).toMatchObject({ text: '192.0.2.128/26', one: false });
	expect(sought('192.0.2.5/25')).toMatchObject({
		says: expect.stringContaining('Did you mean 192.0.2.0/25?') as string
	});
	expect(sought('192.0.2.10-192.0.2.20')).toMatchObject({
		says: expect.stringContaining('is more than one range') as string
	});
});
