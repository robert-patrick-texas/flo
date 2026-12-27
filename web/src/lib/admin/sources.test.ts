import { expect, test } from 'vitest';
import { fieldsOf, optionsOf, sourceName, SOURCES } from './sources.ts';

const STORED = { view: 'default', fields: { site: 'Site code' }, page: 1000, verify: false };

test('options that nobody touched go back as they came', () => {
	expect(optionsOf('infoblox', fieldsOf(STORED), STORED)).toEqual(STORED);
	expect(optionsOf('hirdir', fieldsOf({ depth: 2 }), { depth: 2 })).toEqual({ depth: 2 });
});

test('the attributes of Infoblox are an object', () => {
	const typed = { ...fieldsOf(STORED), fields: 'site=Site\ntag:vlan = VLAN' };
	expect(optionsOf('infoblox', typed, STORED)).toEqual({
		...STORED,
		fields: { site: 'Site', 'tag:vlan': 'VLAN' }
	});
	const text = JSON.stringify(optionsOf('infoblox', { view: '', fields: '', list: '' }, STORED));
	expect(JSON.parse(text)).toEqual({ page: 1000, verify: false });
});

test('a source has only the options of its kind', () => {
	const typed = { view: 'inside', fields: 'site=Site', list: 'aws' };
	expect(optionsOf('provider', typed)).toEqual({ list: 'aws' });
	expect(optionsOf('infoblox', typed)).toEqual({ view: 'inside', fields: { site: 'Site' } });
	expect(optionsOf('as-data', typed)).toEqual({});
});

test('a firewall is no source that flo reads by itself, and has its name in the ranking', () => {
	expect(SOURCES.map((s): string => s.value)).not.toContain('palo-alto');
	expect(sourceName('palo-alto')).toBe('Palo Alto firewall');
});
