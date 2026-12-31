<script lang="ts">
	/** Adds or changes a server: a name for addresses and ports inside, and how the Internet reaches each of them. One request saves it all. */
	import { tick, untrack } from 'svelte';
	import { api, type Schema } from '../api/client.ts';
	import { count } from '../format.ts';
	import Field from '../forms/Field.svelte';
	import { timeInput } from '../time.ts';
	import Editor from './Editor.svelte';
	import EntryRow from './EntryRow.svelte';
	import {
		blank,
		countsAgain,
		entriesOf,
		lineOf,
		MOST_ENTRIES,
		type Server
	} from './enterprise.ts';
	import { moment } from './words.ts';

	let { server, onclose }: { server?: Server | undefined; onclose: () => void } = $props();
	const old = untrack(() => server);
	/** The field has no seconds, and one hour of the year comes twice. So a time that nobody changed goes back as it came. */
	const kept = (text: string, stored: string | undefined): string | undefined =>
		stored && text === timeInput(stored) ? stored : moment(text);
	let name = $state(old?.name ?? '');
	let note = $state(old?.note ?? '');
	let from = $state(timeInput(old?.from));
	let to = $state(timeInput(old?.to));
	let lines = $state(old ? old.entries.map(lineOf) : [blank()]);
	const known = new Map(untrack(() => lines).map((l, i) => [l.key, old?.entries[i]]));
	/** The rows of the last question, by their keys: a mistake stays with its row when another one goes. */
	let sent = $state.raw<number[]>([]);
	let full = $state('');
	let rows = $state<HTMLElement>();

	function body(): Schema['EnterpriseServerInput'] {
		const [a, b] = [kept(from, old?.from), kept(to, old?.to)];
		return {
			name: name.trim(),
			note: note.trim(),
			entries: entriesOf(lines),
			...(a ? { from: a } : {}),
			...(b ? { to: b } : {})
		};
	}
	const again = $derived.by(() => {
		try {
			return countsAgain(old, body());
		} catch {
			return true; // a port that nobody can read is another one
		}
	});
	/** A row that comes or goes changes the form as typing does: what the API said about the one before no longer holds. */
	const changed = (at: HTMLElement): boolean =>
		at.dispatchEvent(new Event('change', { bubbles: true }));
	async function focusRow(i: number): Promise<void> {
		await tick();
		const all = rows?.querySelectorAll<HTMLElement>('.range input, .add');
		all?.[Math.min(i, Math.max(lines.length - 1, 0))]?.focus();
	}
	function add(at: HTMLElement): void {
		full = '';
		if (lines.length >= MOST_ENTRIES)
			return void (full = `A server has ${count(MOST_ENTRIES)} addresses at most.`);
		changed(at);
		lines.push(blank());
		void focusRow(lines.length - 1);
	}
	function remove(i: number, at: HTMLElement): void {
		full = '';
		changed(at);
		lines.splice(i, 1);
		void focusRow(i);
	}
	/** The first one takes the row, and the others get the same ports below it. */
	function many(i: number, ranges: string[], at: HTMLElement): void {
		const line = lines[i];
		if (!line) return;
		if (lines.length - 1 + ranges.length > MOST_ENTRIES)
			return void (full = `These are ${count(ranges.length)} addresses. A server has ${count(MOST_ENTRIES)} at most.`);
		full = '';
		changed(at);
		line.range = ranges[0] ?? '';
		lines.splice(i + 1, 0, ...ranges.slice(1).map((r) => blank(r, line)));
		void focusRow(i + ranges.length - 1);
	}
</script>

<Editor
	title={old ? `Change ${old.name}` : 'Add a server'}
	said="{name} is saved."
	{onclose}
	send={(dry_run) => {
		sent = lines.map((l) => l.key);
		const input = body(); // not in a promise: `answer` takes one that fails for a server that is away
		return old
			? api.PUT('/enterprise-servers/{id}', {
					params: { path: { id: old.id }, query: { revision: old.revision, dry_run } },
					body: input
				})
			: api.POST('/enterprise-servers', { params: { query: { dry_run } }, body: input });
	}}
>
	{#snippet children(wrong)}
		<Field label="Name" required maxlength={120} bind:value={name} error={wrong.of('name')} />
		<div class="server-entries" bind:this={rows}>
			<div class="heads" aria-hidden="true">
				<b>Inside</b><span>Protocol</span><span>Ports</span><span>Reached from the Internet</span>
			</div>
			{#each lines as l, i (l.key)}
				{const at = $derived(sent.indexOf(l.key))}
				<EntryRow
					bind:line={() => l, (now) => (lines[i] = now)}
					n={i + 1}
					known={known.get(l.key)}
					of={(field) => (at < 0 ? undefined : wrong.of(`entries.${at}.${field}`))}
					onmany={(ranges, el) => many(i, ranges, el)}
					onremove={lines.length > 1 || old?.entries.length === 0
						? (el) => remove(i, el)
						: undefined}
				/>
			{/each}
			<div>
				<button type="button" class="quiet add" onclick={(e) => add(e.currentTarget)}>
					Add an address
				</button>
				<span class="hint">Or paste a list of addresses into a row.</span>
			</div>
			<p role="alert" class="full">{full}</p>
		</div>
		<div class="two">
			<Field
				label="Since"
				type="datetime-local"
				bind:value={from}
				error={wrong.of('from')}
				help="Empty: always."
			/>
			<Field
				label="Until"
				type="datetime-local"
				bind:value={to}
				error={wrong.of('to')}
				help="To end a server, set this time."
			/>
		</div>
		<Field label="Note" maxlength={500} bind:value={note} error={wrong.of('note')} />
		{#if again}<p class="again">
				flo then counts the days again that still have flow records. Older days stay as they were
				counted.
			</p>{/if}
	{/snippet}
</Editor>

<style>
	/* Five fields stand side by side in a row. */
	:global(dialog:has(.server-entries)) {
		width: min(760px, calc(100vw - 28px));
	}
	.server-entries {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: 8px;
	}
	.heads {
		display: grid;
		grid-template-columns: minmax(0, 1fr) 92px 130px 172px 28px;
		gap: 8px;
		color: var(--ink-secondary);
		font-size: 12.5px;
	}
	.heads b {
		color: var(--ink);
		font-size: 13px;
		font-weight: 600;
	}
	.quiet {
		margin-left: -6px;
	}
	.hint {
		color: var(--ink-muted);
		font-size: 12.5px;
	}
	.full {
		color: var(--ink-error);
		font-size: 12.5px;
	}
	.full:empty {
		display: none;
	}
	.two {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 12px;
	}
	p {
		margin: 0;
	}
	.again {
		padding: 9px 12px;
		border-radius: var(--corner);
		background: var(--surface-alt);
		font-size: 13px;
	}
	@media (max-width: 760px) {
		.heads {
			display: none;
		}
		.two {
			grid-template-columns: minmax(0, 1fr);
		}
	}
</style>
