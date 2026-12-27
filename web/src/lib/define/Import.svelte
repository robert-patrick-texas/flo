<script lang="ts">
	/** A CSV file, from choosing it to applying it. It shows every change and every mistake with its line first. */
	import { useQueryClient } from '@tanstack/svelte-query';
	import { answer, api, type Schema } from '../api/client.ts';
	import Buttons from '../forms/Buttons.svelte';
	import Check from '../forms/Check.svelte';
	import Dialog from '../forms/Dialog.svelte';
	import { Wrong } from '../forms/wrong.svelte.ts';
	import { count, plural } from '../format.ts';
	import Waiting from '../frame/Waiting.svelte';
	import { notices } from '../state/notices.svelte.ts';
	import { session } from '../state/session.svelte.ts';
	import DataTable from '../table/DataTable.svelte';
	import Effect from './Effect.svelte';
	import { noPlan, planned, read, rowWords, send, type Import } from './import.ts';

	interface Props {
		kind: Schema['ImportInput']['kind'];
		title: string;
		/** The columns of its first line. */
		columns: string;
		example: string;
		/** What "replace" takes away, such as "Labels that are not in the file go away." */
		removes: string;
		onclose: () => void;
	}
	let { kind, title, columns, example, removes, onclose }: Props = $props();
	const client = useQueryClient();
	const wrong = new Wrong();
	const gone = new AbortController();
	$effect(() => () => gone.abort());

	let files = $state<FileList>();
	let replace = $state(false);
	let got = $state.raw<Import | null>(null);
	let edits = $state(false);
	let approved = $state(false);
	const plan = $derived(got?.plan);
	const why = $derived(got?.needs_approval ?? plan?.effect.needs_approval);
	/** A large change needs a second yes, and only an admin can give it. */
	const refused = $derived(!!why && !session.may('admin'));
	const changes = $derived(plan ? plan.added + plan.changed + plan.removed : 0);
	const questions = $derived(plan?.questions.length ?? 0);
	/** An answer has no more mistakes than this (contract/openapi/addresses.yaml), so then there can be more. */
	const MOST = 1000;
	const mistakes = $derived(got?.state === 'refused' ? (plan?.mistakes ?? []) : []);

	const check = (e: SubmitEvent): void => {
		e.preventDefault();
		const file = files?.[0];
		if (file)
			void wrong.during(async () => {
				const at = await planned(await send(kind, file, replace), (id) => read(id, gone.signal));
				if (at.state !== 'refused' && (at.state !== 'planned' || !at.plan)) throw noPlan(at);
				got = at;
			});
	};
	async function apply(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		const id = got?.id;
		if (id === undefined) return;
		let done: Import | undefined;
		const ok = await wrong.during(async () => {
			done = await answer(
				api.POST('/imports/{id}/apply', {
					params: { path: { id } },
					body: { replace_edits: edits }
				})
			);
		});
		if (!ok) return;
		if (done?.state !== 'applied')
			notices.say(
				`flo has not applied ${got?.name ?? 'the file'}. Look at the list, then try again.`,
				{
					bad: true
				}
			);
		else {
			const what = [
				changes > 0 || !edits ? plural(changes, 'change') : '',
				edits ? `${plural(questions, 'edit')} replaced` : ''
			];
			notices.say(`${done.name} is imported: ${what.filter(Boolean).join(', ')}.`);
		}
		void client.invalidateQueries();
		onclose();
	}
	function again(): void {
		got = null;
		files = undefined;
		edits = approved = false;
	}
</script>

<Dialog {title} {onclose}>
	{#if got && got.state === 'refused'}
		<div class="part">
			<p role="alert">
				<b>Nothing was imported.</b>
				{got.name} has {mistakes.length > 0
					? plural(mistakes.length, 'mistake')
					: 'a mistake'}{mistakes.length >= MOST ? ' or more' : ''}. Put it right, then choose the
				file again.
			</p>
			<DataTable
				caption="Mistakes in the file"
				cols={[
					{ id: 'line', name: 'Line', text: (m) => (m.line ? count(m.line) : ''), right: true },
					{ id: 'field', name: 'Column', text: (m) => m.field },
					{ id: 'message', name: 'What is wrong', text: (m) => m.message }
				]}
				rows={mistakes.map((m, i) => ({ ...m, i }))}
				key={(m) => String(m.i)}
				height={320}
			/>
			<button class="control" onclick={again}>Choose another file</button>
		</div>
	{:else if got && plan}
		<form class="part" onsubmit={apply}>
			<p role="status">
				<b>{got.name}</b> adds {count(plan.added)}, changes {count(plan.changed)} and removes
				{count(plan.removed)}. {count(plan.same)} stay as they are.
			</p>
			{#if changes > 0}
				<DataTable
					caption="Changes"
					cols={[
						{ id: 'line', name: 'Line', text: (r) => (r.line ? count(r.line) : ''), right: true },
						{ id: 'change', name: 'Change', text: (r) => r.change },
						{ id: 'object', name: 'What', text: (r) => r.object },
						{ id: 'before', name: 'Before', text: (r) => rowWords(r.before) },
						{ id: 'after', name: 'After', text: (r) => rowWords(r.after) }
					]}
					rows={plan.rows.map((r, i) => ({ ...r, i }))}
					key={(r) => String(r.i)}
					height={260}
				/>
				{#if plan.rows.length < changes}<p>
						Only the first {count(plan.rows.length)} of {count(changes)} changes are here.
					</p>{/if}
				<Effect effect={{ ...plan.effect, needs_approval: '' }} />
			{/if}
			{#if questions > 0}
				<DataTable
					caption="Edits made in flo that the file would replace"
					cols={[
						{ id: 'object', name: 'Edited in flo', text: (q) => q.object },
						{ id: 'field', name: 'What', text: (q) => q.field },
						{ id: 'winner', name: 'Value now', text: (q) => q.winner_value },
						{ id: 'loser', name: 'In the file', text: (q) => q.loser_value }
					]}
					rows={plan.questions}
					key={(q) => `${q.id}:${q.object}:${q.field}`}
					height={200}
				/>
				{#if !refused}
					<Check
						label="Take the values of the file"
						help="Without this, what was edited in flo stays."
						bind:checked={edits}
					/>
				{/if}
			{/if}
			{#if refused}
				<p><b>An admin has to import this file.</b> {why}</p>
				<div class="foot">
					<button type="button" class="control" onclick={onclose}>Cancel</button>
					<button type="button" class="control" onclick={again}>Choose another file</button>
				</div>
			{:else}
				{#if why}<Check label="Yes, do it" help={why} bind:checked={approved} />{/if}
				<Buttons
					main="Import"
					working="Importing"
					{wrong}
					disabled={(changes === 0 && !(edits && questions > 0)) || (!!why && !approved)}
					oncancel={onclose}
				>
					<button type="button" class="control" onclick={again}>Choose another file</button>
				</Buttons>
			{/if}
		</form>
	{:else}
		<form class="part" onsubmit={check}>
			<p>The first line names the columns: <code>{columns}</code>. For example:</p>
			<pre>{example}</pre>
			<label>
				<b>CSV file</b>
				<input type="file" accept=".csv,text/csv" required bind:files />
			</label>
			<Check label="Remove what the file does not name" help={removes} bind:checked={replace} />
			{#if wrong.busy}<Waiting rows={2} reading="the file" />{/if}
			<Buttons main="Check the file" working="Checking" {wrong} oncancel={onclose} />
		</form>
	{/if}
</Dialog>

<style>
	.part {
		display: grid;
		gap: 14px;
	}
	.part > .control {
		justify-self: start;
	}
	.foot {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
	}
	p,
	pre {
		margin: 0;
	}
	pre {
		overflow: auto;
		padding: 10px 12px;
		border-radius: var(--corner);
		background: var(--tint);
		font-size: 12.5px;
	}
	label {
		display: grid;
		gap: 6px;
		font-size: 13px;
	}
	input::file-selector-button {
		height: max(30px, var(--touch));
		margin-right: 10px;
		padding: 0 12px;
		border: 1px solid var(--edge-control);
		border-radius: var(--corner);
		background: var(--surface);
		color: var(--ink);
		font: inherit;
	}
	input {
		width: 100%;
		min-height: max(32px, var(--touch));
		color: var(--ink);
	}
</style>
