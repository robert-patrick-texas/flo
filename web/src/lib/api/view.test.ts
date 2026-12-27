import { expect, test } from 'vitest';
import { viewFor } from './view.ts';

const site = { field: 'site', values: ['101'] };
const router = { field: 'router', values: ['301'] };

test('a router in the selection turns counted traffic into what the router saw', () => {
	expect(viewFor('counted', [site, router])).toBe('interface');
	expect(viewFor('counted', [site])).toBe('counted');
	expect(viewFor('counted', [{ ...router, field: 'carrier' }])).toBe('interface');
	expect(viewFor('counted', [{ ...router, op: 'not' }])).toBe('counted');
	expect(viewFor('outside', [router])).toBe('outside');
});
