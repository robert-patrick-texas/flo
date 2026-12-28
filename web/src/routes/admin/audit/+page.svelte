<script lang="ts">
	/** Who did what, newest first. Nobody can change it here: only a command on the server clears its older part (D-31). */
	import { api, type Schema } from '#lib/api/client.ts';
	import { take } from '#lib/api/file.ts';
	import { useGet } from '#lib/ask/ask.ts';
	import Filter from '#lib/admin/Filter.svelte';
	import Find from '#lib/admin/Find.svelte';
	import { changed } from '#lib/admin/imports.ts';
	import Listing from '#lib/admin/Listing.svelte';
	import { choices, usePages } from '#lib/admin/lists.ts';
	import Title from '#lib/admin/Title.svelte';
	import { KINDS_AUDIT, moment } from '#lib/admin/words.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import type { Col } from '#lib/table/DataTable.svelte';
	import { at } from '#lib/time.ts';
	import { useKept } from './kept.ts';

	type Row = Schema['AuditEntry'];
	let find = $state('');
	let span = $state({ from: '', to: '' });
	const SPAN = [
		['From', 'from'],
		['To', 'to']
	] as const;
	const accounts = useGet(
		() => ['accounts', 'choices'],
		(signal) => api.GET('/accounts', { params: { query: { state: 'all', limit: 1000 } }, signal })
	);
	const action = $derived(focus.option('action') ?? '');
	const kind = $derived(focus.option('kind') ?? '');
	const by = $derived(Number(focus.option('by')) || undefined);
	const from = $derived(moment(span.from));
	const to = $derived(moment(span.to));
	/** What the filters say, for the list and for the file. */
	const asked = $derived({
		find,
		...(kind ? { kind } : {}),
		...(action ? { action } : {}),
		...(by ? { by } : {}),
		...(from ? { from } : {}),
		...(to ? { to } : {})
	});
	const entries = usePages(
		() => ['audit', asked],
		(page, signal) => api.GET('/audit', { params: { query: { ...page, ...asked } }, signal })
	);
	const kept = useKept();
	let saving = $state(false);
	async function saveAll(): Promise<void> {
		if (saving) return;
		saving = true;
		await take(
			api.GET('/audit/file', { params: { query: asked }, parseAs: 'blob' }),
			'flo-audit.csv'
		).finally(() => (saving = false));
	}
	const ACTIONS: Record<string, string> = {
		created: 'Added',
		changed: 'Changed',
		disabled: 'Disabled',
		enabled: 'Enabled',
		deleted: 'Deleted',
		opened: 'Opened',
		viewed: 'Viewed',
		exported: 'Exported',
		'signed-in': 'Signed in',
		'sign-in-failed': 'Sign-in failed',
		corrected: 'Corrected stored flows',
		searched: 'Searched',
		cleared: 'Cleared'
	};
	const actions = [
		{ value: '', name: 'Anything' },
		...Object.entries(ACTIONS).map(([value, name]) => ({ value, name }))
	];
	const kinds = [
		{ value: '', name: 'Anything' },
		...KINDS_AUDIT,
		{ value: 'audit', name: 'The audit' }
	];
	const cols: Col<Row>[] = [
		{ id: 'at', name: 'When', whole: true, text: (r) => at(r.at) },
		{ id: 'by', name: 'Who', cell: who },
		{ id: 'action', name: 'Did', text: (r) => ACTIONS[r.action] ?? r.action },
		{ id: 'what', name: 'What', cell: what },
		{ id: 'change', name: 'Change', cell: change, minor: true }
	];
</script>

{#snippet who(r: Row)}{r.by}{#if r.address}<small>{r.address}</small>{/if}{/snippet}
{#snippet what(r: Row)}{r.name ?? r.object_id ?? ''}<small>
		{r.kind.replaceAll(/[-_]/g, ' ')}
	</small>{/snippet}
{#snippet change(r: Row)}
	{const all = $derived(changed(r.before, r.after))}
	{#if r.reason}<span>Reason: {r.reason}</span>{/if}
	{#each all.slice(0, 4) as c (c)}<span>{c}</span>{/each}
	{#if all.length > 4}<details>
			<summary>{all.length - 4} more</summary>
			{#each all.slice(4) as c (c)}<span>{c}</span>{/each}
		</details>{/if}
{/snippet}

<Title
	title="Audit"
	lead="Each change, each sign-in, each export, and each look at a watched or threat range.{kept.time
		? ` An entry stays for ${kept.time}.`
		: ''} To clear older ones, an admin runs flo audit clear on the server."
/>
<Listing
	title="What people did"
	ask={entries}
	{cols}
	key={(r) => String(r.id)}
	nothing="Nothing matches."
>
	{#snippet tools()}
		<button class="quiet" aria-disabled={saving} onclick={saveAll}>
			{saving ? 'Saving' : 'Save as CSV'}
		</button>
	{/snippet}
	{#snippet filters()}
		<Find label="Find a name" bind:value={find} />
		<Filter label="Did" name="action" options={actions} />
		<Filter label="With" name="kind" options={kinds} />
		<Filter label="Who" name="by" options={choices(accounts.data, (a) => a.name, 'Anyone')} />
		{#each SPAN as [name, id] (id)}
			<label>
				{name}
				<input type="datetime-local" bind:value={span[id]} />
			</label>
		{/each}
	{/snippet}
</Listing>

<style>
	small,
	span {
		display: block;
	}
	small {
		color: var(--ink-muted);
	}
	label {
		display: flex;
		align-items: center;
		gap: 6px;
		color: var(--ink-secondary);
		font-size: 13px;
	}
	input {
		height: max(32px, var(--touch));
		padding: 0 6px;
		border: 1px solid var(--edge-control);
		border-radius: var(--corner);
		background: var(--surface);
		color: var(--ink);
		font-size: 13.5px;
	}
</style>
