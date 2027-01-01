/** The words of the forms that say where the traffic of an interface is measured. */
import type { Schema } from '../api/client.ts';
import type { Choice } from './words.ts';

/** At which end of the router the traffic counts that arrives on an interface. */
export const MEASURED: readonly (Choice & { value: Schema['Measured'] })[] = [
	{ value: 'arriving', name: 'As it arrives' },
	{ value: 'leaving', name: 'Where it leaves, on the LANs' }
];
export const measuredHelp =
	'As it arrives, as a rule. Where it leaves: only for a tunnel or a line without a monitor. Then each LAN of the router needs a monitor with input and output.';
