/** What each kind of job does, beside its name. A test of flo-worker holds this list and its kinds together. */
export const DOES: Readonly<Record<string, string>> = {
	'alerts-test': 'Sends a test message',
	'backward-search': 'Looks for earlier contact with a watched range',
	clean: 'Removes old rows, such as of the audit',
	'count-pairs': 'Counts who talked to whom',
	'count-servers': 'Counts the traffic of servers',
	'count-tunnels': 'Counts the traffic of tunnels',
	discover: 'Asks a router for its interfaces',
	export: 'Makes a file of an export',
	'host-names': 'Looks up the names of hosts',
	'import-check': 'Checks a file before the import',
	'read-source': 'Reads a source, such as vakr',
	rebuild: 'Counts stored flows again',
	'remove-flows': 'Removes stored flows'
};
