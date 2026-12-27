/**
 * Which records a chart reads (contract/query.md, "Which flows"). A chart of counted traffic turns to what the
 * routers saw as soon as the selection names one: the router that counted the inbound traffic of a site stands in a data
 * center. `model.ViewFor` does the same for the commands.
 */
import type { Schema } from './client.ts';

type View = Schema['Query']['view'];

const ROUTER_FIELDS = new Set(['router', 'interface', 'circuit', 'carrier', 'role']);

/** Give it the terms of the search text too, as POST /search/parse returns them. */
export function viewFor(view: View, terms: readonly Schema['Term'][]): View {
	const named = terms.some((term) => term.op !== 'not' && ROUTER_FIELDS.has(term.field));
	return view === 'counted' && named ? 'interface' : view;
}
