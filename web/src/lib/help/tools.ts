/** The addresses of a router, an interface or a site in the other tools, from what an admin wrote down (Admin, Settings). */
import type { Schema } from '../api/client.ts';

export interface Thing {
	kind: 'router' | 'interface' | 'site';
	/** The name of the router or of the interface. */
	name: string;
	/** The code of the site. */
	code?: string;
	/** Of an interface: the name of its router. */
	router?: string;
}
export interface ToolLink {
	tool: string;
	href: string;
}

type Key = Exclude<keyof Schema['ToolLinks'], 'revision'>;
const KEYS: Record<Thing['kind'], readonly [Key, string][]> = {
	router: [
		['vakr_router', 'vakr'],
		['hirdir_router', 'hirdir']
	],
	interface: [['vakr_interface', 'vakr']],
	site: [
		['hirdir_site', 'hirdir'],
		['sunstone_site', 'sunstone']
	]
};

/** Only http and https: an address with a script in it would run on the page. */
function safe(address: string): boolean {
	try {
		return ['http:', 'https:'].includes(new URL(address).protocol);
	} catch {
		return false;
	}
}

export function toolLinks(links: Schema['ToolLinks'] | undefined, of: Thing): ToolLink[] {
	const words: Record<string, string> = {
		name: of.kind === 'interface' ? (of.router ?? '') : of.name,
		code: of.code ?? '',
		interface: of.kind === 'interface' ? of.name : ''
	};
	const out: ToolLink[] = [];
	for (const [key, tool] of KEYS[of.kind]) {
		const href = (links?.[key] ?? '').replace(/\{(name|code|interface)\}/g, (_, word: string) =>
			encodeURIComponent(words[word] ?? '')
		);
		if (href && safe(href)) out.push({ tool, href });
	}
	return out;
}
