/** Bringing a CSV file in: read it, let flo check it, and wait for its plan. Nothing changes before the person says so. */
import { answer, api, ApiProblem, type Schema } from '../api/client.ts';
import { readText } from '../forms/file.ts';

export type Import = Schema['Import'];
const AGAIN = 700;
const LONGEST = 5 * 60_000;

const problem = (title: string, next: string): ApiProblem =>
	new ApiProblem({ code: 'file', status: 0, title, next });

export async function send(
	kind: Schema['ImportInput']['kind'],
	file: File,
	replace: boolean
): Promise<Import> {
	const read = await readText(file);
	if ('wrong' in read) throw problem(read.wrong, '');
	return answer(
		api.POST('/imports', {
			body: { kind, name: file.name.slice(0, 200), content: read.text, replace }
		})
	);
}

export const read = (id: number, signal: AbortSignal): Promise<Import> =>
	answer(api.GET('/imports/{id}', { params: { path: { id } }, signal }));

/** Asks until flo has checked the file. */
export async function planned(
	first: Import,
	ask: (id: number) => Promise<Import>,
	wait = (ms: number) => new Promise((done) => setTimeout(done, ms)),
	now = () => performance.now()
): Promise<Import> {
	const end = now() + LONGEST;
	let at = first;
	while (at.state === 'checking') {
		if (now() > end)
			throw problem(
				'flo is still checking the file.',
				'Look under Admin, Address data, or ask for the health of flo-worker.'
			);
		await wait(AGAIN);
		at = await ask(at.id);
	}
	return at;
}

/** flo ended the check in another way, such as when somebody else applied or dropped the file meanwhile. */
export const noPlan = (at: Import): ApiProblem =>
	problem(
		`flo has no plan for ${at.name}: it is ${at.state}.`,
		'Look at the list, then try again.'
	);

/** "code: ops, name: Operations" */
export const rowWords = (row: Record<string, string> | undefined): string =>
	Object.entries(row ?? {})
		.map(([k, v]) => `${k}: ${v === '' ? 'nothing' : v}`)
		.join(', ');
