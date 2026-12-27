/**
 * Address ranges as people type them: checked while they type, with what would be right. The API checks them again
 * (internal/settings/prefix.go) and has the last word.
 */
import { plural } from '../format.ts';

export interface Net {
	kind: 4 | 6;
	/** The first address. */
	first: bigint;
	bits: number;
}
const WIDTH = { 4: 32, 6: 128 } as const;

function readAddress(text: string): Net | null {
	const four = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/.exec(text)?.slice(1);
	if (four) {
		if (four.some((n) => Number(n) > 255 || String(Number(n)) !== n)) return null;
		return { kind: 4, first: four.reduce((a, n) => a * 256n + BigInt(n), 0n), bits: 32 };
	}
	if (!/^[0-9a-f:.]+$/i.test(text)) return null;
	// The browser reads every form of an IPv6 address, and writes the short one.
	const host = URL.parse(`http://[${text}]/`)?.hostname.slice(1, -1);
	if (host === undefined) return null;
	const [head = '', tail] = host.split('::');
	const parts = (s: string): string[] => (s === '' ? [] : s.split(':'));
	const [a, b] = [parts(head), parts(tail ?? '')];
	const all = [...a, ...new Array<string>(8 - a.length - b.length).fill('0'), ...b];
	return { kind: 6, first: all.reduce((sum, n) => sum * 65536n + BigInt(`0x${n}`), 0n), bits: 128 };
}

const start = (net: Net): bigint => {
	const free = BigInt(WIDTH[net.kind] - net.bits);
	return (net.first >> free) << free;
};

function write({ kind, first, bits }: Net): string {
	const size = kind === 4 ? 8n : 16n;
	const parts = Array.from({ length: kind === 4 ? 4 : 8 }, (_, i) =>
		((first >> (size * BigInt((kind === 4 ? 3 : 7) - i))) & ((1n << size) - 1n)).toString(
			kind === 4 ? 10 : 16
		)
	);
	const address =
		kind === 4
			? parts.join('.')
			: (URL.parse(`http://[${parts.join(':')}]/`)?.hostname.slice(1, -1) ?? parts.join(':'));
	return `${address}/${bits}`;
}

/** "192.0.2.73" or "192.0.2.0/24". null: it is neither. */
export function net(text: string): Net | null {
	const [address = '', bits, more] = text.trim().split('/');
	const found = readAddress(address);
	if (!found || bits === undefined) return found;
	if (more !== undefined || !/^\d{1,3}$/.test(bits) || Number(bits) > found.bits) return null;
	return { ...found, bits: Number(bits) };
}

/** The first and the last address of a range. */
export interface Span {
	kind: 4 | 6;
	first: bigint;
	last: bigint;
}
const inOneForm = (text: string): string => text.trim().replace(/\s*-\s*/g, '-');

/** "192.0.2.73", "192.0.2.0/24" or "192.0.2.10-192.0.2.20". null: it is none of them. */
export function span(text: string): Span | null {
	const [from = '', to, more] = inOneForm(text).split('-');
	if (to === undefined) {
		const at = net(from);
		if (!at) return null;
		const first = start(at);
		return { kind: at.kind, first, last: first + (1n << BigInt(WIDTH[at.kind] - at.bits)) - 1n };
	}
	const [a, b] = [readAddress(from), readAddress(to)];
	if (more !== undefined || !a || a.kind !== b?.kind || b.first < a.first) return null;
	return { kind: a.kind, first: a.first, last: b.first };
}
export const meet = (a: Span, b: Span): boolean =>
	a.kind === b.kind && a.first <= b.last && b.first <= a.last;

/** The largest ranges that make up a span, as the API stores them. */
export function pieces({ kind, first, last }: Span): Net[] {
	const out: Net[] = [];
	for (let at = first; at <= last;) {
		let [size, bits] = [1n, WIDTH[kind] as number];
		while (bits > 0 && at % (size * 2n) === 0n && at + size * 2n - 1n <= last) {
			size *= 2n;
			bits--;
		}
		out.push({ kind, first: at, bits });
		at += size;
	}
	return out;
}

export type Sought = { at: Net; text: string; one: boolean } | { says: string };
/** What a person looks up: one address or one range in its short form, or why it is neither. null: it is a name. */
export function sought(typed: string): Sought | null {
	const text = inOneForm(typed);
	const all = span(text);
	if (!all) return null;
	const wrong = wrongWith(text);
	if (wrong) return wrong;
	const [at, ...more] = pieces(all);
	if (!at || more.length > 0)
		return { says: `${text} is more than one range. Look up one, such as 192.0.2.0/24.` };
	const one = net(text) !== null && !text.includes('/');
	const short = write(at);
	return { at, text: one ? short.slice(0, short.indexOf('/')) : short, one };
}

/** Whether all of b lies in a. */
export const holds = (a: Net, b: Net): boolean =>
	a.kind === b.kind && a.bits <= b.bits && start({ ...b, bits: a.bits }) === start(a);

/** Two addresses with a dash, or the reason why they are no range. undefined: it has no dash. */
function pair(text: string): string | null | undefined {
	const at = text.indexOf('-');
	if (at < 0) return undefined;
	const [a, b] = [readAddress(text.slice(0, at)), readAddress(text.slice(at + 1))];
	if (!a || !b) return `${text} is not a range of addresses, such as 192.0.2.10-192.0.2.20.`;
	if (a.kind !== b.kind) return `${text} mixes IPv4 and IPv6.`;
	return b.first < a.first ? `${text} ends before it begins.` : null;
}

export interface Read {
	/** As typed, each once. */
	values: string[];
	mistake?: string;
	/** The same with each mistake put right, when flo knows how. */
	better?: string[];
}

function wrongWith(text: string): { says: string; better?: string } | null {
	const dash = pair(text);
	if (dash !== undefined) return dash === null ? null : { says: dash };
	const found = net(text);
	if (!found) return { says: `${text} is not a range, such as 192.0.2.0/24.` };
	if (found.bits < 2) return { says: `${text} holds half of all addresses or more.` };
	const right = start(found);
	if (right === found.first) return null;
	const better = write({ ...found, first: right });
	return { says: `${text} does not start a range. Did you mean ${better}?`, better };
}

/** One range a line. Commas and spaces part them too. */
export function readRanges(text: string): Read {
	const values = [
		...new Set(
			inOneForm(text)
				.split(/[\s,;]+/)
				.filter(Boolean)
		)
	];
	const wrong = values.flatMap((v) => {
		const w = wrongWith(v);
		return w ? [{ v, ...w }] : [];
	});
	const [first] = wrong;
	if (!first) return { values };
	const more = wrong.length - 1;
	const mistake =
		first.says + (more > 0 ? ` ${plural(more, 'more line is', 'more lines are')} wrong.` : '');
	if (!wrong.every((w) => w.better)) return { values, mistake };
	const right = new Map(wrong.map((w) => [w.v, w.better ?? w.v]));
	return { values, mistake, better: [...new Set(values.map((v) => right.get(v) ?? v))] };
}

/** "3 IPv4 and 1 IPv6 ranges" */
export function counted(ranges: readonly string[]): string {
	const six = ranges.filter((r) => r.includes(':')).length;
	const four = ranges.length - six;
	if (six === 0) return plural(four, 'IPv4 range');
	if (four === 0) return plural(six, 'IPv6 range');
	return `${four} IPv4 and ${six} IPv6 ranges`;
}

/**
 * The ranges of a list that hold the typed address or range, the smallest one first, and those that lie inside it. The first
 * one decides.
 */
export function around<T>(
	typed: Net,
	list: readonly { range: string; of: T }[]
): { holding: { range: string; of: T }[]; within: { range: string; of: T }[] } {
	const nets = list.flatMap((x) => {
		const n = net(x.range);
		return n ? [{ ...x, n }] : [];
	});
	const strip = ({ range, of }: { range: string; of: T }) => ({ range, of });
	return {
		holding: nets
			.filter((x) => holds(x.n, typed))
			.sort((a, b) => b.n.bits - a.n.bits)
			.map(strip),
		within: nets.filter((x) => x.n.bits > typed.bits && holds(typed, x.n)).map(strip)
	};
}

export interface Neighbors {
	/** Another one has the very same range. */
	taken: { range: string; of: string }[];
	/** Who has smaller ranges in these, and who has larger ones around them. */
	inside: string[];
	around: string[];
}
const place = (n: Net, bits: number): string => `${n.kind}/${bits}/${start({ ...n, bits })}`;

/** How ranges stand to those of others. Each one is looked up by its start, so that thousands of them take no time. */
export function neighbors(
	mine: readonly string[],
	others: readonly { net: Net; range: string; of: string }[]
): Neighbors {
	const nets = mine.flatMap((r) => {
		const all = span(r);
		return all ? pieces(all) : [];
	});
	const at = new Map(nets.map((n) => [place(n, n.bits), n]));
	const sizes = [...new Set(nets.map((n) => n.bits))];
	const theirs = new Map(others.map((o) => [place(o.net, o.net.bits), o]));
	const wider = [...new Set(others.map((o) => o.net.bits))];
	const taken = nets.flatMap((n) => theirs.get(place(n, n.bits)) ?? []);
	const inside = others.filter((o) =>
		sizes.some((bits) => bits < o.net.bits && at.has(place(o.net, bits)))
	);
	const around = nets.flatMap((n) =>
		wider.filter((bits) => bits < n.bits).flatMap((bits) => theirs.get(place(n, bits)) ?? [])
	);
	const names = (list: readonly { of: string }[]): string[] => [...new Set(list.map((x) => x.of))];
	return {
		taken: taken.map(({ range, of }) => ({ range, of })),
		inside: names(inside),
		around: names(around)
	};
}
