/** All rows behind a chart, as a file that the server makes. The page looks how far it is, and offers the file. */
import { answer, api, ApiProblem, type Schema } from '../api/client.ts';
import { take } from '../api/file.ts';
import { plural } from '../format.ts';
import { notices } from '../state/notices.svelte.ts';

const FIRST = 500;
const LONGEST = 5000;
/** After this the file is still made. The page stops looking, and says so. */
const PATIENCE = 30 * 60_000;

/** No answer, too many questions, or a server that is away for a moment. The server goes on with the file. */
const PASSING = new Set([0, 429, 502, 503, 504]);

/** null: this look was lost, and the next one can work. */
async function look(id: number): Promise<Schema['Export'] | null> {
	try {
		return await answer(api.GET('/exports/{id}', { params: { path: { id } } }));
	} catch (e) {
		if (e instanceof ApiProblem && PASSING.has(e.problem.status)) return null;
		throw e;
	}
}

const fileOf = ({ id, file_name }: Schema['Export']): Promise<void> =>
	take(api.GET('/exports/{id}/file', { params: { path: { id } }, parseAs: 'blob' }), file_name);

const wait = (ms: number): Promise<void> => new Promise((done) => setTimeout(done, ms));

export async function exportAll(
	ask: Omit<Schema['ExportRequest'], 'format'>,
	format: 'csv' | 'json' = 'csv'
): Promise<void> {
	const first = notices.say('flo makes the file. You can go on working.');
	const until = Date.now() + PATIENCE;
	try {
		let job = await answer(api.POST('/exports', { body: { ...ask, format } }));
		for (
			let ms = FIRST;
			job.state === 'waiting' || job.state === 'running';
			ms = Math.min(LONGEST, ms * 1.5)
		) {
			if (Date.now() > until) throw new Error('The file takes long. Ask for a shorter period.');
			await wait(ms);
			job = (await look(job.id)) ?? job;
		}
		if (job.state === 'failed') throw new Error(job.error ?? 'The file was not made. Try again.');
		notices.say(`${job.file_name} is ready: ${plural(job.rows, 'row')}.`, {
			link: { text: 'Download', run: () => fileOf(job) }
		});
	} catch (e) {
		notices.say(e instanceof Error ? e.message : 'The file was not made. Try again.', {
			bad: true
		});
	} finally {
		notices.close(first);
	}
}
