/** The views of Explore that are always there. It imports nothing: the test of a real server takes the list too (e2e-server). */
export const TABS: readonly (readonly [path: string, name: string])[] = [
	['', 'Overview'],
	['/talkers', 'Top talkers'],
	['/conversations', 'Conversations'],
	['/compare', 'Compare'],
	['/time', 'Over time'],
	['/map', 'Map'],
	['/sankey', 'Sankey'],
	['/heatmap', 'Heatmap'],
	['/shares', 'Shares'],
	['/rankings', 'Rankings'],
	['/records', 'Flow records']
];
