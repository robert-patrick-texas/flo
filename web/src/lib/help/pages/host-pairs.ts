/** Two panels of Relationships: what two hosts did by the hour, and the list Host pairs. The text of the page in insight.ts takes them in. */
import type { Help, Section } from '../texts.ts';

export const HOST_PAIRS = [
	{
		title: 'The two hosts by the hour',
		first: 'Click "Hosts", then a host, and then one of its pairs',
		line: 'What the chosen host and the other one sent each other, hour by hour.'
	},
	{
		title: 'Host pairs',
		first: 'Click "Hosts", and then a host',
		line: 'Each host that the chosen one talked to, and since when.',
		shows:
			'one row for each other host and application, with bytes each way and the hours in which they talked.',
		read: 'sent is what the chosen host sent. “None seen” means that no router counted this way. First and Last are the start of an hour.',
		do: 'click a host to see what the two did. Open Conversations for ports and single connections.'
	}
] as const satisfies readonly Section[];

export default [] satisfies readonly Help[];
