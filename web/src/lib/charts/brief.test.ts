import { expect, test } from 'vitest';
import { brief, hostOnly } from './brief.ts';
import { shorts } from './series.ts';

test('a long name is cut, and one that just fits is not', () => {
	expect(brief(['Enterprise', 'Partner'], 8)).toEqual(['Enterpri…', 'Partner']);
	expect(brief(['Backup 12'], 8)).toEqual(['Backup 12']);
	expect(brief(['Enterprise', 'Enterprise'], 8)).toEqual(['Enterpri…', 'Enterpri…']);
});

test('names that begin alike keep the part that differs', () => {
	expect(brief(['Internet business', 'Internet other', 'Enterprise'], 8)).toEqual([
		'…business',
		'…other',
		'Enterpri…'
	]);
	expect(brief(['198.18.20.0/24', '198.18.3.0/24', '2001:db8:1:20::/64'], 7)).toEqual([
		'…20.0/24',
		'…3.0/24',
		'2001:db…'
	]);
	expect(brief(['Example network 65536', 'Example network 65537'], 12)).toEqual([
		'…65536',
		'…65537'
	]);
	expect(brief(['abcdefghij', 'abcdefghijk'], 4)).toEqual(['…j', '…jk']);
});

test('two different names never look the same', () => {
	const names = [1, 2].flatMap((a) =>
		[1, 12, 123].flatMap((b) => [
			`198.18.${b}.0/2${a}`,
			`198.1${a}.${b}.0/24`,
			`2001:db8:${a}:${b}::/64`,
			`2001:db8:${a}:${b}:${b}::/80`,
			`srv-dc${a}-${b}.example.com`,
			`Example network ${a} of ${b}`
		])
	);
	for (let most = 7; most < 24; most++)
		expect(
			brief(names, most).filter((n, i, all) => all.indexOf(n) !== i),
			String(most)
		).toEqual([]);
});

test('a host loses its domain, and an address loses nothing', () => {
	expect(hostOnly('s01-ws-010.example.com')).toBe('s01-ws-010');
	expect(hostOnly('192.0.2.25')).toBe('192.0.2.25');
	expect(hostOnly('2001:db8::1')).toBe('2001:db8::1');
});

test('short names of a set tell each one apart', () => {
	expect(shorts(['Voice and video', 'Microsoft 365', 'Backup'])).toEqual([
		'Voice',
		'M365',
		'Backup'
	]);
	expect(shorts(['Example network 65536', 'Example network 65537', 'Other'])).toEqual([
		'…65536',
		'…65537',
		'Other'
	]);
	expect(shorts(['198.18.20.0/24', '198.18.3.0/24'])).toEqual(['…20.0/24', '…3.0/24']);
	// With more room a name is whole.
	expect(shorts(['Voice and video', 'File services'], 13)).toEqual(['Voice', 'File services']);
});
