/** The pages of flo, in the order of the header. */
import type { Schema } from '../api/client.ts';

export interface PageLink {
	name: string;
	href: string;
	/** The least role that sees it. */
	role?: Schema['AccountRole'];
}
export interface PageGroup {
	name: string;
	pages: PageLink[];
}

export const PAGES: readonly (PageLink | PageGroup)[] = [
	{ name: 'Explore', href: '/explore' },
	{ name: 'Dashboards', href: '/dashboards' },
	{
		name: 'Insight',
		pages: [
			{ name: 'Internet and cloud', href: '/insight/internet' },
			{ name: 'Relationships', href: '/insight/relationships' },
			{ name: 'Security', href: '/insight/security' },
			{ name: 'Capacity', href: '/insight/capacity' },
			{ name: 'Path', href: '/insight/path' },
			{ name: 'VPN and partners', href: '/insight/tunnels' },
			{ name: 'Server', href: '/servers' }
		]
	},
	{ name: 'Investigations', href: '/investigations' },
	{
		name: 'Definitions',
		pages: [
			{ name: 'Labels', href: '/labels' },
			{ name: 'Groups', href: '/groups' },
			{ name: 'Applications', href: '/applications' },
			{ name: 'Tags', href: '/tags' },
			{ name: 'Organizations', href: '/organizations' },
			{ name: 'Servers', href: '/enterprise-servers' },
			{ name: 'Host names', href: '/host-names' }
		]
	},
	{ name: 'Data quality', href: '/quality' },
	{ name: 'Admin', href: '/admin', role: 'admin' }
];

export const isGroup = (p: PageLink | PageGroup): p is PageGroup => 'pages' in p;

/** /dashboards/100 belongs to /dashboards. */
export const isAt = (path: string, href: string): boolean =>
	path === href || path.startsWith(href + '/');
