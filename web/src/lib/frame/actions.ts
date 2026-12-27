/**
 * What the menu of every panel offers beyond its own rows. A part of flo that can do something with a chart, such as "Add to
 * dashboard" or "Pin to an investigation", adds one entry here, and each chart on each page has it.
 */
import type { Schema } from '../api/client.ts';

export interface PanelFacts {
	title: string;
	/** What the chart asked. */
	question: Schema['Query'];
	info?: Schema['Info'];
}
export interface PanelAction {
	name: string;
	role: Schema['AccountRole'];
	run: (panel: PanelFacts) => void | Promise<void>;
}

export const ACTIONS: PanelAction[] = [];

/** A chart that another route than /query answers. Its panel has no question for the entries above. */
export type OtherChart = Pick<Schema['PinInput'], 'title' | 'visual' | 'source' | 'ask'>;
/** What flo can do with such a chart. The part of flo that does it puts itself here, and PinButton.svelte calls it. */
export const OTHER: { pin?: (chart: OtherChart) => Promise<void> } = {};
