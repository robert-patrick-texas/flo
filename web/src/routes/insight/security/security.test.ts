import { expect, test } from 'vitest';
import type { Schema } from '#lib/api/client.ts';
import { missing } from '#lib/frame/states.ts';
import { setZone } from '#lib/time.ts';
import { contactNumbers, fanNumbers } from './numbers.ts';
import {
	ending,
	headline,
	KINDS,
	notesOf,
	of,
	pairs,
	patterns,
	tally,
	times,
	type Contact,
	type Fan,
	type Verdict
} from './security.ts';

const contact = (n: number, verdict: Verdict, kind = 'threat', direction = 'out'): Contact =>
	({
		host: { address: `198.18.1.${n}` },
		far: { address: '203.0.113.9' },
		watch: { class: kind },
		verdict,
		direction
	}) as Contact;
const info = (status = 'complete', notes: string[] = []): Schema['Info'] =>
	({ coverage: { status, notes, silent: [], lost: 0, share: 1 } }) as unknown as Schema['Info'];
const say = (items: Contact[], status?: string, ranges = 2): string =>
	headline({ items, ranges, info: info(status) });

test('one answer of 241 is not nobody, and one that is missing is not all', () => {
	const says = (answered: number | null) =>
		fanNumbers([{ host: { name: '', address: '' }, answered } as Fan]).rows[0]?.cells[5];
	expect([says(1 / 241), says(0.996), says(null)]).toEqual(['0.4%', '99.6%', null]);
});

test('the headline has the worst that happened with a threat', () => {
	const allowed = [contact(1, 'through', 'watched'), contact(2, 'not-known', 'watched')];
	expect(say(allowed)).toBe('2 contacts with a watched range');
	expect(say([...allowed, contact(3, 'tried')])).toBe(
		'1 contact with a threat from inside, stopped at the firewall'
	);
	expect(
		say([contact(3, 'through'), contact(3, 'through', 'threat', 'in'), contact(4, 'tried')])
	).toBe('1 contact with a threat got through the firewall');
	expect(say([contact(3, 'blocked'), contact(4, 'not-known')])).toContain('flo cannot tell');
	expect(say(Array.from({ length: 1000 }, (_, n) => contact(n, 'tried')))).toMatch(
		/^At least 1,000 /
	);
});

test('only a threat gets through: with a watched range, what passes is allowed', () => {
	const name = (verdict: Verdict, kind: string) => of(contact(1, verdict, kind));
	expect(name('through', 'watched')).toEqual({ name: 'Allowed', tone: 'neutral' });
	expect(name('through', 'threat')).toEqual({ name: 'Got through', tone: 'error' });
	expect(name('tried', 'watched')).toEqual({ name: 'Tried, and was stopped', tone: 'neutral' });
});

test('the headline of the patterns names the host that is unusual, and not the one that is always busy', () => {
	const fan = (name: string, more: Partial<Fan>): Fan =>
		({ host: { name }, hosts: 1, usual: 1, bytes: 1, usual_bytes: 1, ...more }) as Fan;
	const busy = fan('busy.example.com', { hosts: 241, usual: 240 });
	const scan = fan('scan.example.com', { hosts: 90, usual: 14 });
	const few = fan('few.example.com', { hosts: 4, usual: 1 });
	const sender = fan('sender.example.com', { bytes: 32.8e9, usual_bytes: 3.94e9 });
	const says = (items: Fan[], sent: Fan[] = []) =>
		patterns({ items, info: info() }, { items: sent, info: info() });
	expect(says([busy, few])).toBe('busy contacted 241 hosts in one hour, and usually 240');
	expect(says([busy, few], [sender])).toBe('sender sent 32.8 GB in one hour, and usually 3.94 GB');
	expect(says([busy, scan])).toBe('scan contacted 90 hosts in one hour, and usually 14');
	expect(says([busy, scan], [sender])).toMatch(/^sender/);
	// Nobody knows what is usual, so nobody is unusual.
	const fresh = fan('new.example.com', { hosts: 300, usual: null, bytes: 9e9, usual_bytes: null });
	expect(says([fresh, busy], [fresh])).toBe('new contacted 300 hosts in one hour');
	expect(patterns({ items: [busy], info: info() })).toMatch(/^busy/);
});

test('a list that is cut has a count of at least so many, but for the threats, which come first', () => {
	const kind = (id: string) => KINDS.find((k) => k.id === id)!;
	const watched = Array.from({ length: 999 }, (_, n) => contact(n, 'through', 'watched'));
	const list = [contact(5000, 'tried'), ...watched];
	expect(tally(list, kind('watched'))).toEqual({ n: 999, least: true });
	expect(tally(list, kind('tried'))).toEqual({ n: 1, least: false });
	expect(tally(list.slice(1), kind('watched')).least).toBe(false);
	expect(say(list)).toBe('1 contact with a threat from inside, stopped at the firewall');
	const threats = Array.from({ length: 1000 }, (_, n) => contact(n, 'tried'));
	expect(tally(threats, kind('watched'))).toEqual({ n: 0, least: true });
});

test('the file of the contacts says of which range each one is', () => {
	const c = {
		...contact(1, 'tried'),
		host: { name: 'pc-1.example.com', address: '198.18.1.1' },
		watch: { class: 'threat', prefix: '203.0.113.0/24', reason: 'Example' },
		first: '2026-12-26T09:00:00Z',
		last: '2026-12-26T14:00:00Z'
	} as Contact;
	const { columns, rows } = contactNumbers([c]);
	expect(rows[0]?.cells).toHaveLength(columns.length);
	expect(rows[0]?.cells).toEqual(
		expect.arrayContaining(['Tried, and was stopped', '198.18.1.1', '203.0.113.0/24', 'threat'])
	);
});

test('no contact is said only when flo looked, and missed nothing', () => {
	expect(say([], 'complete', 0)).toBe('No range is watched yet');
	expect(say([])).toBe('No contact with a watched or threat range was seen');
	expect(say([], 'incomplete')).toBe('No contact is known, and data is missing');
	expect(say([], 'none')).toBe('Nothing is known of this period');
});

test('a list that is cut says so, also when the data is complete', () => {
	const cut = info('complete', ['There are more than 1000 contacts.']);
	expect(missing(cut)).toEqual(['There are more than 1000 contacts.']); // the notice above the lists says it
	expect(notesOf([cut])).toEqual([]);
	expect(
		notesOf([
			info('incomplete', ['S99 has no router.']),
			info('incomplete', ['S99 has no router.', 'More.'])
		])
	).toEqual(['More.']);
	expect(notesOf([undefined, cut])).toHaveLength(1);
});

test('a contact both ways is one, and the words of a range and of an amount', () => {
	expect(
		pairs([contact(1, 'through'), contact(1, 'through', 'threat', 'in'), contact(2, 'tried')])
	).toBe(2);
	expect([times(5, null), times(5, 0), times(0, 0), times(15, 10), times(1200, 100)]).toEqual([
		'not known',
		'usually none',
		'as usual',
		'1.5 times',
		'12 times'
	]);
	const now = Date.parse('2026-12-27T10:00:00Z');
	expect(ending('2026-12-26', now)).toEqual({ text: 'Ended 2026-12-26', tone: 'attention' });
	expect(ending('2026-12-27', now).text).toBe('2026-12-27, soon');
	expect([ending('2027-03-31', now), ending(null, now)]).toEqual([
		{ text: '2027-03-31' },
		{ text: 'No end' }
	]);
	// The 26th goes on in New York when it is over in UTC.
	setZone('America/New_York');
	expect(ending('2026-12-26', Date.parse('2026-12-27T04:59:00Z')).text).toBe('2026-12-26, soon');
	expect(ending('2026-12-26', Date.parse('2026-12-27T05:00:00Z')).text).toBe('Ended 2026-12-26');
	setZone('UTC');
});
