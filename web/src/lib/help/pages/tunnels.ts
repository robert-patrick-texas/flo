/** VPN and partners: the encrypted traffic outside beside what comes out of it. */
import type { Help } from '../texts.ts';

export default [
	{
		routes: ['/insight/tunnels'],
		title: 'VPN and partners',
		what: 'Whether the encrypted traffic of each VPN, zero trust service and partner carries what comes out inside.',
		sections: [
			{ title: 'Headline', line: 'How many connections need a look.' },
			{
				title: 'VPN and partners',
				line: 'Each connection with its tunnels, outside beside inside.',
				shows:
					'the encrypted traffic outside the firewall, and what comes out of it inside. It is the same traffic.',
				read: '✓ means that the outside can carry the inside. ▲ means that something is missing. Or a tunnel is not as you said.',
				do: 'read the line under the sign. It says what to look at.'
			},
			{
				title: '<A connection> over time',
				first: 'Click a connection',
				line: 'Its inside, and each tunnel with a color of its own.'
			},
			{
				title: 'What <a connection> is used for',
				first: 'Click a connection',
				line: 'The applications inside it, the largest first.'
			}
		],
		can: [
			'Click a connection to see its tunnels over time. Click it again to go back.',
			{
				role: 'admin',
				line: 'Add a connection: its gateway outside, and what comes out inside.'
			},
			{
				role: 'admin',
				line: 'Change under Admin, Settings, Limits, by which numbers flo judges.'
			}
		],
		words: [],
		guide: 'insight'
	}
] satisfies readonly Help[];
