import { expect, test } from 'vitest';
import { from, nothing } from './words.ts';

const empty = { find: '', show: 'all', role: 'admin', lookups: false } as const;

test('an empty list says why, and what this person can do', () => {
	expect(nothing(empty)).toBe(
		'No host has a name yet. Add one, or import a file. flo asks no name server. To change that, turn on worker.reverse_dns with "flo config edit" on the server.'
	);
	expect(nothing({ ...empty, lookups: true })).toBe(
		'No host has a name yet. Add one, or import a file. flo asks your name servers about hosts with traffic, every ten minutes.'
	);
	// The options did not come: nobody guesses.
	expect(nothing({ ...empty, lookups: undefined })).toBe(
		'No host has a name yet. Add one, or import a file.'
	);
	expect(nothing({ ...empty, role: 'operator', lookups: undefined })).toBe(
		'No host has a name yet. Add one. An admin decides whether flo asks your name servers.'
	);
	expect(nothing({ ...empty, role: 'read-only', lookups: undefined })).toBe(
		'No host has a name yet. Operators and admins can add one. An admin decides whether flo asks your name servers.'
	);
});

test('a filter or a search that finds nothing says so', () => {
	expect(nothing({ ...empty, show: 'given' })).toBe(
		'No given name yet. Add one, or import a file.'
	);
	expect(nothing({ ...empty, show: 'looked-up', lookups: true })).toBe(
		'No looked-up name yet. flo asks your name servers about hosts with traffic, every ten minutes.'
	);
	expect(nothing({ ...empty, find: '192.0.2.0/24' })).toBe('No name fits "192.0.2.0/24".');
});

test('a name says which system it comes from, and who gave it in flo', () => {
	expect(from({ source: 'flo', updated_by: 'Example Admin' })).toBe('flo, Example Admin');
	expect(from({ source: 'flo' })).toBe('flo');
	expect(from({ source: 'csv', updated_by: 'Example Admin' })).toBe('CSV');
	expect(from({ source: 'dns' })).toBe('Name server');
});
