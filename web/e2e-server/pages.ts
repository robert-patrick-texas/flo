import { SECTIONS } from '../src/lib/admin/sections.ts';
import { TABS } from '../src/lib/explore/tabs.ts';

/** The pages that every role opens. */
export const everybody: readonly string[] = [
	...TABS.map(([path]) => '/explore' + path),
	'/dashboards',
	'/alerts',
	'/labels',
	'/groups',
	'/applications',
	'/tags',
	'/organizations',
	'/quality'
];
export const admin: readonly string[] = SECTIONS.flatMap((s) => s.pages.map((p) => p.href));
