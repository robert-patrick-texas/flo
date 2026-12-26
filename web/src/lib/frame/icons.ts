/** The lines of each icon, in a box of 24. */
export const ICONS = {
	bell: 'M6 9a6 6 0 0 1 12 0c0 6 2 7 2 7H4s2-1 2-7M10 20a2.2 2.2 0 0 0 4 0',
	search: 'M11 4.5a6.5 6.5 0 1 1 0 13a6.5 6.5 0 0 1 0-13M16 16l4.5 4.5',
	share: 'M12 15V4M8 7.5L12 3.5l4 4M5 12v8h14v-8',
	person: 'M12 4a4 4 0 1 1 0 8a4 4 0 0 1 0-8M4.5 20c.8-3.6 3.7-5.5 7.5-5.5s6.7 1.9 7.5 5.5',
	more: 'M5.5 12h.01M12 12h.01M18.5 12h.01',
	table: 'M4 5h16v14H4zM4 10h16M10 10v9',
	menu: 'M4 7h16M4 12h16M4 17h16',
	back: 'M9 6L4 11l5 5M4 11h10a6 6 0 0 1 6 6v1',
	close: 'M7 7l10 10M17 7L7 17',
	filter: 'M4 6h16M7 12h10M10 18h4',
	left: 'M14 6l-6 6 6 6',
	right: 'M10 6l6 6-6 6',
	down: 'M7 10l5 5 5-5',
	check: 'M5 12.5l4.5 4.5L19 7.5',
	silent: 'M5 12h3l2-5 3 10 2-5h1M19 6v7M19 17h.01',
	full: 'M4 18a8.5 8.5 0 1 1 16 0M12 15l4-5',
	shield: 'M12 3.5l7.5 3v5c0 4.5-3 7.7-7.5 9-4.5-1.3-7.5-4.5-7.5-9v-5zM12 8.5v4M12 15.5h.01'
} as const;
export type IconName = keyof typeof ICONS;
