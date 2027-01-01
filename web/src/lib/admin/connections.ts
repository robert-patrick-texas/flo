/** A VPN, a zero trust service or a partner in words, and as the fields of its form. */
import type { Schema } from '../api/client.ts';

export type Connection = Schema['Connection'];
export type Kind = Schema['ConnectionKind'];
type Input = Schema['ConnectionInput'];
type TunnelInput = Schema['TunnelInput'];

/** No connection has more tunnels (contract/openapi/connections.yaml). */
export const MOST_TUNNELS = 16;

export const KINDS: readonly { value: Kind; name: string }[] = [
	{ value: 'vpn', name: 'People on a VPN' },
	{ value: 'zero-trust', name: 'Zero trust' },
	{ value: 'partner', name: 'Partner' }
];
export const kindName = (kind: Kind): string => KINDS.find((k) => k.value === kind)?.name ?? kind;
/** Who is at the other end, and what comes out inside: the first lines of the form. */
export const KIND_HELP: Record<Kind, string> = {
	vpn: 'Each person comes from any address, straight to your gateway.',
	'zero-trust':
		'The person ends in the cloud of the provider. Your connector dials out to that cloud.',
	partner: 'The gateway of another company is at the other end.'
};
/** What the other end is, for each kind. People on a VPN have none: they come from anywhere. */
export const OTHER_HELP: Record<Kind, string> = {
	vpn: 'Empty: anybody, as for people on a VPN.',
	'zero-trust':
		'The addresses of the provider that your connector dials. Or choose its list below.',
	partner: 'The address of the gateway of the partner, as the Internet sees it.'
};
export const USES: readonly { value: TunnelInput['use']; name: string }[] = [
	{ value: 'any', name: 'Any: the nearest, or shared' },
	{ value: 'main', name: 'Main' },
	{ value: 'backup', name: 'Backup' }
];

/** A tunnel of the form. */
export interface Line {
	key: number;
	id: number | undefined;
	outside: string;
	other: string;
	provider: string;
	ends: string;
	use: TunnelInput['use'];
	ports: string;
}
let last = 0;
/** A new tunnel, with the other end of the one before it: mostly the same partner or provider. */
export const blank = (like?: Line): Line => ({
	key: ++last,
	id: undefined,
	outside: '',
	other: like?.other ?? '',
	provider: like?.provider ?? '',
	ends: '',
	use: like?.use === 'main' ? 'backup' : 'any',
	ports: like?.ports ?? ''
});
const text = (id: number | null | undefined): string => (id == null ? '' : String(id));
export const lineOf = (t: Schema['Tunnel']): Line => ({
	key: ++last,
	id: t.id,
	outside: t.outside.join(' '),
	other: (t.other_end ?? []).join(' '),
	provider: text(t.provider_id),
	ends: text(t.ends_at_id),
	use: t.use,
	ports: (t.ports ?? []).join(' ')
});

/** Several values in one field, with spaces, commas or lines between them. */
export const several = (typed: string): string[] => typed.split(/[\s,;]+/).filter(Boolean);
const number = (typed: string): number | null => (typed === '' ? null : Number(typed));
/** One tunnel alone is neither a main one nor a backup. */
export const tunnelsOf = (lines: readonly Line[]): TunnelInput[] =>
	lines.map((l) => ({
		...(l.id === undefined ? {} : { id: l.id }),
		outside: several(l.outside),
		other_end: several(l.other),
		provider_id: number(l.provider),
		ends_at_id: number(l.ends),
		use: lines.length > 1 ? l.use : 'any',
		ports: several(l.ports)
	}));

/** Whether the change gives a tunnel other traffic. Then flo counts the stored days again. */
export function countsAgain(old: Connection | undefined, now: Pick<Input, 'tunnels'>): boolean {
	const taken = (t: TunnelInput): unknown[] => [
		t.id,
		t.outside,
		t.other_end ?? [],
		t.provider_id ?? null,
		t.ports ?? []
	];
	return JSON.stringify(old?.tunnels.map(taken)) !== JSON.stringify(now.tunnels.map(taken));
}

/** Who is at the other end of a tunnel. */
export function otherEnd(t: Pick<Schema['Tunnel'], 'other_end' | 'provider'>): string {
	const list = [...(t.other_end ?? []).map(short), ...(t.provider ? [t.provider.name] : [])];
	if (list.length === 0) return 'anybody';
	return list.length > 2
		? `${list.slice(0, 2).join(', ')} and ${list.length - 2} more`
		: list.join(', ');
}
/** One address without its length, as people write it. */
export const short = (range: string): string =>
	range.replace(range.includes(':') ? /\/128$/ : /\/32$/, '');
/** Where a tunnel ends: its site, or its address here where nobody has said that. */
export const endOf = (t: Pick<Schema['Tunnel'], 'ends_at' | 'outside'>): string =>
	t.ends_at?.name ?? t.outside[0] ?? '';
