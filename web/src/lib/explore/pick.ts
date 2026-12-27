/** A click in a chart of Explore becomes a part of the selection. */
import { focus } from '../state/focus.svelte.ts';
import { learn } from '../state/names.svelte.ts';
import { isChosen } from '../state/terms.ts';

export interface Picked {
	field: string;
	id: string;
	name?: string;
}

/** A term about the near end has no end in its name: it is then the same term as that of the pickers. */
export const termField = (field: string): string => field.replace(/^near\./, '');

/** The other end is a site or a provider: one choice, in two fields. */
const ENDS = ['far.site', 'far.provider'];
export const rivals = (field: string): string[] => (ENDS.includes(field) ? ENDS : [field]);

/** Whether exactly this is chosen. */
const isOnly = (p: Picked): boolean => {
	const chosen = focus.picked(p.field);
	return chosen.length === 1 && chosen[0] === p.id;
};

/**
 * Narrows to one value, or to several at once, such as both ends of a stream: one step, and one Back. The same again takes
 * it away. `add` keeps the other values of the field.
 */
export function narrow(values: readonly Picked[], add = false): void {
	// A value without a word, such as "no carrier", cannot be asked for.
	const real = values.filter((v) => v.id !== '').map((v) => ({ ...v, field: termField(v.field) }));
	const first = real[0];
	if (!first) return;
	if (real.length === 1 && add) return focus.toggle(first.field, first.id, first.name, true);
	for (const v of real) if (v.name) learn(v.field, v.id, v.name);
	const fields = real.flatMap((v) => rivals(v.field));
	const others = focus.view.choices.filter((c) => !fields.some((f) => isChosen(c.term, f)));
	const terms = real.map((v) => ({ term: { field: v.field, op: 'is' as const, values: [v.id] } }));
	focus.set({ choices: real.every(isOnly) ? others : [...others, ...terms] });
}

/** For a chart about one field. */
export const pickOf =
	(field: string) =>
	(id: string, name: string, add = false): void =>
		narrow([{ field, id, name }], add);
