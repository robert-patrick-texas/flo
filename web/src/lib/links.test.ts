import { expect, test } from 'vitest';
import { linkOf, linkTo } from './links.ts';

test('each thing has its page', () => {
	expect(linkTo({ kind: 'site', id: '101' })).toBe('/sites/101');
	expect(linkTo({ kind: 'host', id: '2001:db8::1' })).toBe('/hosts/2001%3Adb8%3A%3A1');
	expect(linkTo({ kind: 'server', id: '101' })).toBe('/enterprise-servers/101');
	expect(linkOf('near.site', '101')).toBe('/sites/101');
	expect(linkOf('app', '106')).toBe('/apps/106');
});

test('what is no thing has no page', () => {
	expect(linkOf('far.site', '1')).toBeUndefined();
	expect(linkOf('app', '1')).toBeUndefined();
	expect(linkOf('organization', '0')).toBeUndefined();
	expect(linkTo({ kind: 'port', id: '445' })).toBeUndefined();
});
