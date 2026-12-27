/** Bringing a CSV file in: read it, let flo check it, and wait for its plan. Nothing changes before the person says so. */
import { answer, api, ApiProblem, type Schema } from '../api/client.ts';

export type Import = Schema['Import'];
/** The API takes no more (contract/openapi/addresses.yaml). */
export const MOST = 32 * 1024 * 1024;
const AGAIN = 700;
const LONGEST = 5 * 60_000;

const problem = (title: string, next: string): ApiProblem =>
	new ApiProblem({ code: 'file', status: 0, title, next });

/** The text of a file. One that is not UTF-8 would lose letters without a word, so it is refused. */
export async function textOf(file: Blob): Promise<string> {
	if (file.size > MOST)
		throw problem('The file is larger than 32 MB.', 'Cut it into smaller files.');
	try {
		return new TextDecoder('utf-8', { fatal: true }).decode(await file.arrayBuffer());
	} catch {
		throw problem(
			'The file is not UTF-8 text.',
			'Save it again as "CSV UTF-8", then choose it again.'
		);
	}
}

export async function send(
	kind: Schema['ImportInput']['kind'],
	file: File,
	replace: boolean
): Promise<Import> {
	const content = await textOf(file);
	return answer(
		api.POST('/imports', { body: { kind, name: file.name.slice(0, 200), content, replace } })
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
