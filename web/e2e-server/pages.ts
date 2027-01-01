import { SECTIONS } from '../src/lib/admin/sections.ts';
import { TABS } from '../src/lib/explore/views.ts';

/** The pages that every role opens. */
export const everybody: readonly string[] = [
	...TABS.map(([path]) => '/explore' + path),
	'/dashboards',
	'/insight/internet',
	'/insight/relationships',
	'/insight/relationships?view=hosts',
	'/insight/security',
	'/insight/capacity',
	'/insight/path',
	'/insight/tunnels',
	'/investigations',
	'/alerts',
	'/labels',
	'/groups',
	'/applications',
	'/tags',
	'/organizations',
	'/enterprise-servers',
	'/host-names',
	'/quality',
	'/help'
];
export const admin: readonly string[] = SECTIONS.flatMap((s) => s.pages.map((p) => p.href));
