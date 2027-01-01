/** Panels that stand on several pages. Each one has its text here, once. */
import type { Section } from './texts.ts';

export const TRAFFIC: Section = {
	title: 'Traffic by <application>',
	line: 'Traffic over time. In stands above the line, out below it.'
};
export const OTHER_END: Section = {
	title: 'Where the other end is',
	line: 'Data center, cloud, Internet or field site. One square is 1%.'
};
export const CONVERSATIONS: Section = {
	title: 'Conversations',
	line: 'Which two hosts talked, how much, and which routers saw it.'
};
export const CHANGED: Section = {
	title: 'What changed',
	line: 'The applications that grew or fell the most since an earlier time.'
};
export const MAP: Section = {
	title: 'Sites and data centers',
	line: 'Where the traffic is. A larger dot is a busier site. The marks of data centers all have the same size: the list of sites has their traffic.'
};
export const BUSIEST_SITES: Section = {
	title: 'Busiest sites',
	line: 'The sites with the most traffic, in and out.'
};
export const BUSIEST_HOSTS: Section = {
	title: 'Busiest hosts',
	line: 'The hosts with the most traffic, in and out.'
};
export const SERVICES: Section = {
	title: 'By service',
	line: 'The protocol, and the port of the side that answered.'
};
export const ADDRESS: Section = {
	title: '<The address>',
	line: 'What flo knows of it, such as its site and its range. Its class says whether it is yours.'
};
export const HOSTS_AT: Section = {
	title: 'Hosts at <its site>',
	line: 'Which hosts of the site use the most.'
};
export const HOSTS_BEYOND: Section = {
	title: 'Hosts that <its site> talks to',
	line: 'The hosts at the other end.'
};
export const EVENTS: Section = {
	title: 'What happened to it',
	line: 'When the router restarted, went silent, or changed what it sends.'
};
export const PROPOSALS: Section = {
	title: 'Proposals',
	line: 'Interfaces that the router measures in another way than flo is told. Confirm each one, or turn it down.'
};
export const HOURS: Section = {
	title: 'By hour and weekday',
	line: 'When it is busy. A cell is the average of that hour over the period.'
};
export const WHO_TO_WHAT: Section = {
	title: 'Who talks to what',
	line: 'From a region or a site, through an application, to the other end.',
	shows: 'how traffic goes from one end, through an application, to the other end.',
	read: 'a wider band is more traffic. Each column adds up to the same total.',
	do: 'click a name or a band to see only that traffic.'
};
export const NETWORKS: Section = {
	title: 'Networks by application',
	line: 'Which application talks to which site, cloud or provider.',
	shows: 'how much traffic each application has with each network.',
	read: 'the key below has the colors from low to high. Gray lines in a cell mean no data, and not zero.',
	do: 'click a cell to see only that traffic.'
};
