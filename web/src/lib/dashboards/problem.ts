/** Mistakes in the form of those from the API, so that forms show all alike. */
import { ApiProblem } from '../api/client.ts';
import type { Panel } from './looks.ts';

export const apiProblem = (title: string, next: string): ApiProblem =>
	new ApiProblem({ code: 'not_possible', status: 422, title, next });

/** The API names a panel by its number. The person knows it by its title, and `id` is the first one of them. */
export function inPanels(
	e: ApiProblem,
	panels: readonly Panel[]
): { problem: ApiProblem; id: string | undefined } {
	const at = (field: string): number => Number(/^content\.panels\.(\d+)/.exec(field)?.[1] ?? NaN);
	const { fields = [] } = e.problem;
	const named = fields.map((f) => {
		const n = at(f.field);
		const title = panels[n]?.title;
		return title === undefined ? f : { ...f, message: `Panel ${n + 1}, ${title}: ${f.message}` };
	});
	const first = fields.map((f) => panels[at(f.field)]).find((p) => p !== undefined);
	return { problem: new ApiProblem({ ...e.problem, fields: named }), id: first?.id };
}
