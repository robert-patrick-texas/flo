import { expect, test } from 'vitest';
import { brief, hostOnly } from './brief.ts';

test('a long name is cut, and one that just fits is not', () => {
	expect(brief(['Enterprise', 'Partner'], 8)).toEqual(['Enterpri…', 'Partner']);
	expect(brief(['Backup 12'], 8)).toEqual(['Backup 12']);
});

test('two names that begin alike are told apart by their end', () => {
	expect(brief(['Internet business', 'Internet other', 'Enterprise'], 8)).toEqual([
		'…business',
		'…et other',
		'Enterpri…'
	]);
});

test('a host loses its domain, and an address loses nothing', () => {
	expect(hostOnly('s01-ws-010.example.com')).toBe('s01-ws-010');
	expect(hostOnly('192.0.2.25')).toBe('192.0.2.25');
	expect(hostOnly('2001:db8::1')).toBe('2001:db8::1');
});
