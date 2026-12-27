<script lang="ts">
	/** The rules: when each one opens an alert, whether it can be judged, and how often it did. */
	import { useQueryClient } from '@tanstack/svelte-query';
	import { answer, api } from '../api/client.ts';
	import { useGet } from '../ask/ask.ts';
	import { count } from '../format.ts';
	import Panel from '../frame/Panel.svelte';
	import { focus } from '../state/focus.svelte.ts';
	import { chipText, need } from '../state/names.svelte.ts';
	import { notices } from '../state/notices.svelte.ts';
	import { session } from '../state/session.svelte.ts';
	import DataTable, { type Col } from '../table/DataTable.svelte';
	import RuleForm from './RuleForm.svelte';
	import {
		FIRST,
		formOf,
		fresh,
		kindName,
		termsOf,
		type Form,
		type Input,
		type Rule
	} from './rules.ts';
	import Severity from './Severity.svelte';

	const client = useQueryClient();
	const list = useGet(
		() => ['alerts', 'rules', 'all'],
		(signal) =>
			api.GET('/alert-rules', { params: { query: { state: 'all', limit: 1000 } }, signal })
	);
	$effect(() => need((list.data?.items ?? []).flatMap(termsOf)));
	const may = $derived(session.may('operator'));
	let form = $state.raw<{ start: Form; rule?: Rule } | null>(null);
	/** The rule whose switch waits for the server. */
	let busy = $state<string | number | null>(null);

	/** Another page can send people here with a selection: "tell me when this traffic changes". */
	const begin = (chart = false): Form => ({
		...fresh(focus.empty && !chart ? 'router' : 'traffic', focus.terms),
		direction: focus.view.direction === 'total' ? 'both' : focus.view.direction
	});
	/** "Make an alert" of a chart opens the form at once, and only once: add.ts. */
	let opened = false;
	$effect(() => {
		const asked = may && focus.option('new') !== null;
		if (asked && !opened) form = { start: begin(true) };
		opened = asked;
	});
	function close(): void {
		form = null;
		focus.setOption('new', null);
	}
	const again = (): void => void client.invalidateQueries({ queryKey: ['alerts'] });

	async function during(
		id: string | number,
		change: () => Promise<unknown>,
		said: string
	): Promise<void> {
		if (busy !== null) return;
		busy = id;
		try {
			await change();
			notices.say(said);
		} catch (e) {
			notices.say(e instanceof Error ? e.message : 'It was not saved.', { bad: true });
		} finally {
			busy = null;
			again();
		}
	}
	const turn = (r: Rule): Promise<void> =>
		during(
			r.id,
			() =>
				answer(
					api.PUT('/alert-rules/{id}', {
						params: { path: { id: r.id }, query: { revision: r.revision } },
						body: {
							name: r.name,
							kind: r.kind,
							severity: r.severity,
							content: r.content, // as it is stored: a form can hold less
							enabled: !r.enabled
						}
					})
				),
			r.enabled ? `${r.name} is off. Its open alerts close.` : `${r.name} is on.`
		);
	const add = (input: Input): Promise<void> =>
		during(
			input.name,
			() => answer(api.POST('/alert-rules', { body: input })),
			`${input.name} is on.`
		);
	const missing = $derived(
		FIRST.filter((f) => !(list.data?.items ?? []).some((r) => r.kind === f.input.kind))
	);

	const cols: Col<Rule>[] = [
		{ id: 'name', name: 'Rule', cell: rule, sort: (r) => r.name },
		{ id: 'severity', name: 'Severity', cell: severity, sort: (r) => r.severity },
		{ id: 'kind', name: 'Kind', text: (r) => kindName(r.kind), sort: (r) => r.kind, minor: true },
		{ id: 'open', name: 'Open now', text: (r) => count(r.open), sort: (r) => r.open, right: true },
		{
			id: 'week',
			name: 'In 7 days',
			text: (r) => count(r.opened_week),
			sort: (r) => r.opened_week,
			right: true,
			minor: true
		},
		{ id: 'on', name: 'On', cell: on, sort: (r) => (r.enabled ? 0 : 1) }
	];
</script>

{#snippet rule(r: Rule)}
	{#if may}<button class="name" onclick={() => (form = { start: formOf(r), rule: r })}>
			{r.name}<span class="sr-only">, change</span>
		</button>{:else}<b>{r.name}</b>{/if}
	<p>{r.in_words}{r.restricted ? '. Only operators and admins see it.' : '.'}</p>
	{#if termsOf(r).length > 0}<p>
			Chosen: {termsOf(r)
				.map(chipText)
				.map((c) => `${c.kind} ${c.value}`)
				.join(', ')}
		</p>{/if}
	{#if r.problem}<p class="problem"><span aria-hidden="true">▲</span> {r.problem}</p>{/if}
{/snippet}
{#snippet severity(r: Rule)}<Severity of={r.severity} />{/snippet}
{#snippet on(r: Rule)}
	<button
		class="switch"
		role="switch"
		aria-checked={r.enabled}
		aria-label={r.name}
		aria-disabled={!may || busy !== null}
		onclick={() => may && void turn(r)}
	>
		<i></i><span aria-hidden="true">{r.enabled ? 'On' : 'Off'}</span>
	</button>
{/snippet}

<Panel title="Rules" ask={list}>
	{#snippet tools()}
		{#if may}<button class="control" onclick={() => (form = { start: begin() })}>
				Add a rule
			</button>{/if}
	{/snippet}
	{#snippet children(l)}
		{#if l.items.length > 0}
			<DataTable
				caption="Alert rules"
				{cols}
				rows={l.items}
				key={(r) => String(r.id)}
				height={640}
				order="name"
			/>
		{:else if !may}<p class="none">There is no rule yet. An operator can add one.</p>{/if}
		{#if may && missing.length > 0}
			<div class="first">
				<h3>{l.items.length === 0 ? 'Begin with these' : 'Worth having too'}</h3>
				<ul>
					{#each missing as f (f.input.name)}
						<li>
							<div>
								<b>{f.input.name}</b>
								<p>{f.why}</p>
							</div>
							<button
								class="control"
								aria-disabled={busy !== null}
								onclick={() => void add(f.input)}
							>
								Add<span class="sr-only">: {f.input.name}</span>
							</button>
						</li>
					{/each}
				</ul>
			</div>
		{/if}
	{/snippet}
</Panel>
{#if form}
	<RuleForm start={form.start} rule={form.rule} onclose={close} onsaved={again} />
{/if}

<style>
	p {
		margin: 2px 0 0;
		color: var(--ink-secondary);
		font-size: 13px;
	}
	.problem {
		color: var(--ink-attention);
	}
	.name {
		min-height: var(--touch);
		padding: 0;
		border: 0;
		background: none;
		color: var(--ink-link);
		font-weight: 600;
		text-align: left;
	}
	.name:hover {
		text-decoration: underline;
	}
	.switch {
		display: inline-flex;
		align-items: center;
		gap: 8px;
		min-width: 74px;
		min-height: max(28px, var(--touch));
		padding: 0;
		border: 0;
		background: none;
		color: var(--ink);
		font-size: 13px;
	}
	.switch i {
		position: relative;
		width: 34px;
		height: 20px;
		border: 1px solid var(--edge-control);
		border-radius: 10px;
		background: var(--surface);
	}
	.switch i::after {
		position: absolute;
		top: 3px;
		left: 3px;
		width: 12px;
		height: 12px;
		border-radius: 50%;
		background: var(--ink-muted);
		content: '';
	}
	.switch[aria-checked='true'] i {
		border-color: var(--action);
		background: var(--action);
	}
	.switch[aria-checked='true'] i::after {
		left: 17px;
		background: var(--on-brand);
	}
	.first {
		margin-top: 16px;
	}
	h3 {
		margin: 0 0 8px;
		font: 600 14px/20px var(--font-body);
	}
	ul {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(260px, 1fr));
		gap: 10px;
		margin: 0;
		padding: 0;
		list-style: none;
	}
	li {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 12px;
		padding: 10px 12px;
		border: 1px solid var(--border);
		border-radius: var(--corner);
	}
	.none {
		padding: 24px 0;
		text-align: center;
	}
</style>
