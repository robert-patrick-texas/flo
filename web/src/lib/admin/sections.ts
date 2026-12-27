/** The pages under Admin, in the order of their menu. */
export interface Section {
	name: string;
	/** They are the real ones also while the demo is shown: who may use flo. */
	real?: true;
	pages: readonly { name: string; href: string }[];
}

export const SECTIONS: readonly Section[] = [
	{
		name: 'Collection',
		pages: [
			{ name: 'Collector health', href: '/admin' },
			{ name: 'Routers', href: '/admin/routers' },
			{ name: 'Interfaces', href: '/admin/interfaces' },
			{ name: 'Circuits', href: '/admin/circuits' },
			{ name: 'SNMP credentials', href: '/admin/snmp' }
		]
	},
	{
		name: 'Addresses',
		pages: [
			{ name: 'Places', href: '/admin/places' },
			{ name: 'Address data', href: '/admin/addresses' },
			{ name: 'Published servers', href: '/admin/servers' },
			{ name: 'Imports', href: '/admin/imports' },
			{ name: 'Sources', href: '/admin/sources' },
			{ name: 'Conflicts', href: '/admin/conflicts' }
		]
	},
	{
		name: 'People',
		real: true,
		pages: [
			{ name: 'Users', href: '/admin/users' },
			{ name: 'Tokens', href: '/admin/tokens' },
			{ name: 'Audit', href: '/admin/audit' }
		]
	},
	{
		name: 'flo',
		pages: [
			{ name: 'Settings', href: '/admin/settings' },
			{ name: 'Jobs', href: '/admin/jobs' },
			{ name: 'Disabled objects', href: '/admin/disabled' },
			{ name: 'Dashboards', href: '/admin/dashboards' }
		]
	}
];

/** /admin/routers/301 belongs to /admin/routers, and only /admin itself to /admin. */
export const isHere = (path: string, href: string): boolean =>
	path === href || (href !== '/admin' && path.startsWith(href + '/'));

/** Whether what this page shows belongs to the demo, while the demo is shown. */
export const isDemo = (path: string): boolean =>
	!SECTIONS.some((s) => s.real && s.pages.some((p) => isHere(path, p.href)));

export const nameOfPage = (path: string): string =>
	SECTIONS.flatMap((s) => s.pages).find((p) => isHere(path, p.href))?.name ?? 'Admin';
