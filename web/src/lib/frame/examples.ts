/** What the search box offers while nothing is typed: each one works in every network, and shows a word that it knows. */
import type { Schema } from '../api/client.ts';

const example = (name: string, text: string): Schema['Suggestion'] => ({
	text,
	start: 0,
	ref: { kind: text, id: text, name }
});
export const EXAMPLES: readonly Schema['Suggestion'][] = [
	example('Traffic with the Internet', 'internet'),
	example('The same, begun from outside', 'internet started:there'),
	example('Who shares files', 'port 445'),
	example('All but backups', '-app:backup'),
	example('Contact with a threat address', 'threat')
];
/** The class of a threat needs this role (contract/query.md). */
export const examplesFor = (operator: boolean): readonly Schema['Suggestion'][] =>
	operator ? EXAMPLES : EXAMPLES.filter((e) => e.text !== 'threat');
