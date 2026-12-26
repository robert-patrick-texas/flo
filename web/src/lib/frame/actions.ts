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
