/** The short help of every page: what it answers, and what a person can do there. The guide in docs/guide says more. */
export interface Help {
	title: string;
	/** The question that the page answers. */
	what: string;
	/** Four at most. */
	tips: readonly string[];
	/** A page of docs/guide, without its ending. */
	guide: string;
}

const help = (guide: string, title: string, what: string, ...tips: string[]): Help => ({
	title,
	what,
	tips,
	guide
});

const SERVER = help(
	'explore',
	'Server',
	'Who uses a server, from which sites, what it needs, and what an outage would touch.'
);

/** By the route. A page without a text of its own takes that of the path above it. */
export const HELP: Readonly<Record<string, Help>> = {
	'/welcome': help(
		'start',
		'Welcome',
		'What is set up in flo, and what comes next.',
		'Do the steps from the top. Each one opens the page where you do it.',
		'The demo shows every page with a made-up network.'
	),
	'/explore': help(
		'explore',
		'Explore',
		'What uses the network now, and who.',
		'Click a site, an application or a host to see only that. Back takes one step back.',
		'Drag in the chart over time to choose a shorter time.',
		'Type in the search box: an address, a site, or app:backup. A minus before it leaves it out.',
		'Each chart has a menu: its numbers, a file, a picture, and mostly a place on a dashboard.'
	),
	'/explore/conversations': help(
		'explore',
		'Conversations',
		'Which two hosts talked, how much, and which routers saw it.',
		'Open a row for both directions and each router on the way.'
	),
	'/explore/address': help(
		'explore',
		'One address',
		'What one address or range did in this time, and what flo knows of it.',
		'Give a second address to see only what the two said to each other.'
	),
	'/explore/compare': help(
		'explore',
		'Two periods',
		'What changed between two periods.',
		'Choose the period to compare with: the one before, yesterday, last week, or your own.',
		'A change is not sure when less than 99% of one of the two periods is covered. The page then says so.'
	),
	'/explore/records': help(
		'explore',
		'Flow records',
		'The records behind a chart, as the routers sent them.',
		'One transfer can have several records, one from each router. Only one of them counts.'
	),
	'/dashboards': help(
		'dashboards',
		'Dashboards',
		'Charts side by side, for a question that comes again and again.',
		'Copy a dashboard that came with flo to change it.',
		'Most charts can go on a dashboard: open the menu of one. The editor has the circuits.',
		'The search and the period at the top hold for every chart.'
	),
	'/insight/internet': help(
		'insight',
		'Internet and cloud',
		'Which providers and networks outside you use, from which site, and over which circuit.',
		'The view outside the firewall stands beside the one inside. Never add the two: it is the same traffic.'
	),
	'/insight/relationships': help(
		'insight',
		'Relationships',
		'Which sites, groups and organizations talk to each other.',
		'A gray cell with lines is not zero: the router of that site was silent.',
		'The graph opens one host at a time.'
	),
	'/insight/security': help(
		'insight',
		'Security',
		'Who had contact with threat addresses, and which hosts do something unusual.',
		'Unusual is not wrong. Look at the conversations before you act.',
		'Only operators and admins see threat and watched ranges.'
	),
	'/insight/capacity': help(
		'insight',
		'Capacity',
		'How full each circuit is, and when it will be too small.',
		'The figure is the 95th percentile: the line was busier for 5% of the time only.',
		'A forecast says what it assumes. It needs ten working days of flows, and a month makes it better.'
	),
	'/insight/path': help(
		'insight',
		'Path',
		'Which routers carried a conversation, each way.',
		'flo knows only the routers that send flows. What lies between them is a guess, and says so.'
	),
	'/investigations': help(
		'insight',
		'Investigations',
		'Charts that you keep with notes and a ticket number.',
		'Pin a chart from its menu. It opens again with the same selection and the same time.'
	),
	'/labels': help(
		'definitions',
		'Labels',
		'Your names for address ranges, such as Contractors.',
		'Look up an address to see which ranges hold it, and which one wins.',
		'A change shows its effect before you save it.'
	),
	'/groups': help(
		'definitions',
		'Groups',
		'What a group such as Enterprise or Internet includes and leaves out.',
		'A change counts for past flows too: a group applies when you ask.'
	),
	'/applications': help(
		'definitions',
		'Applications',
		'How flo tells which application a flow belongs to.',
		'The rules are tried from the top. The first that fits decides.',
		'A changed rule counts for new flows. An admin can count the stored ones again.'
	),
	'/tags': help(
		'definitions',
		'Tags',
		'Marks on flows that you choose, such as Migration.',
		'A tag marks flows as they arrive, from the moment you save it.'
	),
	'/organizations': help(
		'definitions',
		'Organizations',
		'Which part of the company each address belongs to.',
		'A parent includes its children.',
		'The share with no organization shows which ranges still need one.'
	),
	'/enterprise-servers': help(
		'definitions',
		'Servers',
		'Your names for addresses and ports inside, and which of them the Internet reaches.',
		'To end a server, give it a time in Until. Older flows keep it.'
	),
	'/enterprise-servers/[id]': SERVER,
	'/host-names': help(
		'definitions',
		'Host names',
		'Which name stands beside an address.',
		'flo asks no name server about an address with a given name.',
		'Delete a given name, and the looked-up one shows again.'
	),
	'/quality': help(
		'quality',
		'Data quality',
		'Whether you can trust the numbers, and what is missing.',
		'A gap is never drawn as zero.',
		'An interface without a role is the most common cause of a total that is too small.',
		'A router that has monitors on its LANs only is right, when its tunnel and its line say that they are measured there.'
	),
	'/alerts': help(
		'alerts',
		'Alerts',
		'What is wrong now, what was, and the rules that find it.',
		'An alert closes by itself when its cause ends.',
		'Nothing leaves the server until an admin turns that on.'
	),
	'/admin': help(
		'admin',
		'Admin',
		'How the server is, and everything that flo knows of your network.',
		'Each import shows what it changes before you apply it.',
		'What another system supplies is changed there, and not here.',
		'A DMZ or a VPN is a site of its own. Say whose firewall it lies behind, or nothing counts what it sends.'
	),
	'/hosts': help(
		'explore',
		'Host',
		'What one host is, who it talks to, and what changed.',
		'Its site comes from your address ranges. Its name is the one under Definitions, Host names.'
	),
	'/servers': SERVER,
	'/apps': help('explore', 'Application', 'Who uses an application, where, and how much.'),
	'/routers': help(
		'quality',
		'Router',
		'What one router sends, and whether its flows arrive.',
		'A lost record is one that the router sent and that never came.'
	),
	'/interfaces': help(
		'insight',
		'Interface',
		'What goes over one interface, against its rate and against the counters of the router.',
		'The counters are a little higher: they count the frame around each packet.'
	),
	'/sites': help('explore', 'Site', 'What one site uses, with whom it talks, and what changed.'),
	'/wall': help(
		'dashboards',
		'Wall display',
		'A dashboard for a large screen. Its pages turn by themselves.'
	)
};

/** The text for a route such as "/sites/[id]": its own, or that of the nearest path above it. */
export function helpFor(route: string | null | undefined): Help | undefined {
	for (let at = route ?? ''; at.length > 1; at = at.slice(0, at.lastIndexOf('/')))
		if (HELP[at]) return HELP[at];
	return undefined;
}

const GUIDE = 'https://github.com/robert-patrick-texas/flo/blob/main/docs/guide/';
export const guideHref = (page: string): string => `${GUIDE}${page}.md`;
