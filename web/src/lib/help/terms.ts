/**
 * The words that need one: buttons with an icon only, heads of columns, and terms. 12 words each at most. A tip never holds what a person
 * needs, because a phone shows none. And it never says only what the label says.
 *
 * A button is found by its name for a screen reader, up to the first colon: "Table: Busiest sites" is "Table". A column is found by its
 * head, without an arrow. Anything else that takes the focus can have a tip too: data-tip={TERMS['95th percentile']}.
 */
export const TERMS = {
	// Buttons
	Menu: 'Picture, file, and where the numbers come from',
	Table: 'The numbers behind this panel',
	Help: 'What this page shows. The key ? opens it too',
	Account: 'Change your password, or sign out',
	// Heads of columns: capacity and the Internet
	'Business hours': 'The 95th percentile on workdays from 08:00 to 18:00, the higher way',
	'Over 80%': 'How long the circuit was over 80% of its rate',
	'In 30 days': 'How much a busy hour changes in 30 days',
	Full: 'The day a busy hour reaches the rate, at this growth',
	'On the backup': 'The share of the traffic that the backup carries',
	'Fills its circuit': 'Its Internet traffic, against the rate of its main circuit',
	'Part of its traffic': 'How much of all its traffic is with the Internet',
	Through: 'The data center on the way to the Internet',
	'Clients outside': 'Different hosts that came to the public address',
	'Clients inside': 'Different hosts that reached the server',
	// Conversations, servers and security
	Started: 'Which end began the conversation',
	Counts: 'Whether this record is in the totals. Each packet counts once',
	Clients: 'Different hosts that began to use it',
	Answered: 'How many of the contacted hosts answered. A scan gets few answers',
	Usual: 'The middle value for this hour, over the 7 days before',
	'Against usual': 'What it sent, divided by what is usual',
	'New to it': 'A network that it had not contacted in the kept records',
	'Earlier contact': 'What flo found in the flows from before you added it',
	Public: 'How the Internet reaches it. No: it should not',
	'Share, past day': 'Its part of all traffic in the past 24 hours',
	// Data quality and admin
	Counted: 'How much is in the totals. 0% is right for WAN',
	Suggested: 'The role that its description points to',
	'Entered at': 'The site where the traffic came in',
	Gap: 'What entered, less what left. One router alone is no fault',
	Most: 'The largest share that was lost at one time',
	'At the end': 'The share that was lost at the end of the period',
	Low: 'The lowest full minute of the past day',
	Peak: 'The highest 10 seconds of the past day',
	Lost: 'Records that were sent and never came, in the past hour',
	Dropped: 'How much it sends. flo drops it until you accept it',
	'Names from': 'Who tells flo the names of its interfaces',
	'DMZ or VPN at': 'Whose firewall its traffic comes through',
	Supplies: 'How many things flo has from this source',
	'Who says it': 'The sources of the values in force',
	'In force': 'The value that flo uses now',
	Runs: 'How often flo began it in the past 30 days',
	Failed: 'How often it failed in the past 30 days',
	'Wanted in 30 days': 'How often somebody tried to use it',
	// Terms
	Class: 'Internal is yours. Extranet is a partner. Internet is everybody else',
	Scope: 'Private works only inside a network. Internet is outside the firewall',
	Spool: 'The place on the disk where records wait until they are stored',
	Covered: 'The share of the period for which flo has the flows',
	Rate: 'What the circuit can carry, each way by itself',
	'95th percentile': 'The traffic was higher for only 5% of the time',
	'Busy hour': 'The 95th percentile of the hours of one day',
	'Role of an interface': 'What is on its far side. It says what counts',
	'AS number': 'The number of a network on the Internet, such as a provider',
	DSCP: 'A mark on a packet that asks for priority',
	Unclassified: 'Traffic that no rule of an application matches'
} as const satisfies Record<string, string>;
export type Term = keyof typeof TERMS;

const tips: Readonly<Record<string, string>> = TERMS;
/** The tip of a button or of the head of a column. */
export const tipOf = (name: string): string | undefined =>
	Object.hasOwn(tips, name) ? tips[name] : undefined;
export const tipOfHead = (name: string): string | undefined =>
	tipOf(name.replace(/[↑↓]/g, '').trim());
