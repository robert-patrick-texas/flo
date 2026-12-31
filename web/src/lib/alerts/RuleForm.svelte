<script lang="ts">
	/** Adds a rule, or changes, turns off and deletes one. Each kind shows only its own fields. */
	import { answer, api, type Schema } from '../api/client.ts';
	import Buttons from '../forms/Buttons.svelte';
	import Check from '../forms/Check.svelte';
	import Dialog from '../forms/Dialog.svelte';
	import Field from '../forms/Field.svelte';
	import { Wrong } from '../forms/wrong.svelte.ts';
	import { notices } from '../state/notices.svelte.ts';
	import { session } from '../state/session.svelte.ts';
	import Choose from './Choose.svelte';
	import { inputOf, KINDS, mistakes, UNITS, type Form, type Rule } from './rules.ts';

	import Selected from './Selected.svelte';

	interface Props {
		/** What the form begins with. */
		start: Form;
		/** The stored rule. Without one it is a new rule. */
		rule?: Rule | undefined;
		onclose: () => void;
		onsaved: () => void;
	}
	let { start, rule, onclose, onsaved }: Props = $props();
	// svelte-ignore state_referenced_locally
	let f = $state<Form>({ ...start });
	/** What was typed is judged after the first try, and then with each key. */
	let tried = $state(false);
	const own = $derived<ReturnType<typeof mistakes>>(tried ? mistakes(f) : {});
	let searchWrong = $state<string>();
	let sure = $state(false);
	/** What a person hears once before this rule is saved, such as that it opens a hundred alerts. */
	let warned = $state.raw({ of: '', words: '' });
	const wrong = new Wrong();
	const about = $derived(KINDS.find((k) => k.value === f.kind));
	const unit = $derived(UNITS.find((u) => u.value === f.unit)?.name ?? '');
	const selects = $derived(['traffic', 'unusual', 'fan-out'].includes(f.kind));
	const limits = $derived(f.kind === 'traffic' || f.kind === 'unusual');
	const lasts = $derived(!['contact', 'fan-out', 'reached'].includes(f.kind));

	const id = $derived(rule?.id ?? 0);
	const params = $derived({ path: { id }, query: { revision: rule?.revision ?? 0 } });
	const send = (body: Schema['AlertRuleInput'], dry_run: boolean) =>
		rule
			? api.PUT('/alert-rules/{id}', {
					params: { path: { id }, query: { ...params.query, dry_run } },
					body
				})
			: api.POST('/alert-rules', { params: { query: { dry_run } }, body });

	/** The API takes a search text as it is, and such a rule would never open. So the parser reads it first. */
	async function readable(): Promise<boolean> {
		searchWrong = undefined;
		if (!selects || f.search.trim() === '') return true;
		const read = await answer(api.POST('/search/parse', { body: { text: f.search } }));
		searchWrong = read.mistakes[0]?.message;
		return searchWrong === undefined;
	}
	async function save(): Promise<void> {
		tried = true;
		if (Object.keys(own).length > 0) return;
		let saved = false;
		await wrong.during(async () => {
			if (!(await readable())) return;
			const body = inputOf(f);
			const of = JSON.stringify(body);
			if (body.enabled && warned.of !== of) {
				const effect = (await answer(send(body, true))) as Schema['Effect'];
				warned = { of, words: effect.warnings.join(' ') };
				if (warned.words) return;
			}
			await answer(send(body, false));
			saved = true;
		});
		if (saved) done(`The rule ${f.name.trim()} is saved. flo judges it within a minute.`);
	}
	async function remove(): Promise<void> {
		if (
			await wrong.during(
				async () => void (await answer(api.DELETE('/alert-rules/{id}', { params })))
			)
		)
			done(`The rule ${start.name} is deleted. Its alerts stay in the list.`);
	}
	function done(text: string): void {
		notices.say(text);
		onsaved();
		onclose();
	}
	const of = (field: keyof Form, name: string): string | undefined =>
		own[field] ?? wrong.of(`content.${name}`);
</script>

<Dialog title={rule ? 'Change a rule' : 'Add a rule'} {onclose}>
	<form onsubmit={(e) => (e.preventDefault(), void save())} novalidate>
		{#if !rule}
			<Field label="Kind" bind:value={f.kind} options={KINDS} help={about?.help} />
		{:else}<p class="kind"><b>{about?.name}</b> {about?.help}</p>{/if}
		<Field
			label="Name"
			required
			maxlength={120}
			bind:value={f.name}
			error={wrong.of('name')}
			help="It stands beside each of its alerts"
		/>
		{#if selects}
			{#if f.selection.length > 0}<Selected bind:selection={f.selection} />{/if}
			<Field
				label="Which traffic"
				bind:value={f.search}
				maxlength={500}
				error={searchWrong ?? wrong.of('content.focus')}
				placeholder="site:S01 app:backup"
				help="In the words of the search box. Empty: {f.selection.length > 0
					? 'only the selection'
					: 'all traffic'}"
			/>
		{/if}
		{#if limits}
			<div class="row">
				<Field
					label="Direction"
					bind:value={f.direction}
					options={[
						{ value: 'both', name: 'In and out together' },
						{ value: 'in', name: 'Inbound' },
						{ value: 'out', name: 'Outbound' }
					]}
				/>
				<Field label="Measured in" bind:value={f.unit} options={UNITS} />
			</div>
		{/if}
		{#if f.kind === 'traffic'}
			<div class="row">
				<Field
					label="Over, {unit}"
					inputmode="decimal"
					bind:value={f.over}
					error={of('over', 'over')}
				/>
				<Field
					label="Under, {unit}"
					inputmode="decimal"
					bind:value={f.under}
					error={of('under', 'under')}
				/>
			</div>
		{:else if f.kind === 'unusual'}
			<div class="row">
				<Field
					label="Times the usual"
					required
					inputmode="decimal"
					bind:value={f.times}
					error={of('times', 'times')}
				/>
				<Field
					label="At least, {unit}"
					inputmode="decimal"
					bind:value={f.minimum}
					error={of('minimum', 'minimum')}
					help="Below this it says nothing"
				/>
			</div>
		{:else if f.kind === 'circuit'}
			<Choose
				label="Circuits"
				of="circuits"
				bind:chosen={f.circuits}
				error={wrong.of('content.circuits')}
			/>
			<Field
				label="Over, % of its rate"
				required
				inputmode="decimal"
				bind:value={f.percent}
				error={of('percent', 'percent')}
			/>
		{:else if f.kind === 'router'}
			<Choose
				label="Routers"
				of="routers"
				bind:chosen={f.routers}
				error={wrong.of('content.routers')}
			/>
			<div class="row">
				<Field
					label="Silent, minutes"
					inputmode="numeric"
					bind:value={f.silent}
					error={of('silent', 'silent_minutes')}
				/>
				<Field
					label="Lost records, %"
					inputmode="decimal"
					bind:value={f.percent}
					error={of('percent', 'percent')}
					help="Leave one empty to look only at the other"
				/>
			</div>
		{:else if f.kind === 'contact'}
			<Choose
				label="Ranges"
				of="ranges"
				bind:chosen={f.ranges}
				error={wrong.of('content.ranges')}
			/>
		{:else if f.kind === 'fan-out'}
			<div class="row">
				<Field
					label="Other hosts in an hour"
					required
					inputmode="numeric"
					bind:value={f.contacts}
					error={of('contacts', 'contacts')}
				/>
				<Field
					label="Sent, MB at least"
					inputmode="decimal"
					bind:value={f.minimum}
					error={of('minimum', 'minimum')}
				/>
			</div>
		{/if}
		<div class="row">
			{#if lasts && (f.kind !== 'router' || f.percent.trim() !== '')}
				<Field
					label={f.kind === 'router' ? 'Measure loss for, minutes' : 'For, minutes'}
					inputmode="numeric"
					bind:value={f.minutes}
					error={of('minutes', 'for_minutes')}
				/>
			{/if}
			<Field
				label="Severity"
				bind:value={f.severity}
				options={[
					{ value: 'warning', name: 'Warning' },
					{ value: 'critical', name: 'Critical' }
				]}
			/>
		</div>
		<Check
			label="On"
			bind:checked={f.enabled}
			help="A rule that is off opens nothing, and its open alerts close."
		/>
		{#if warned.words}<p class="kind" role="status">
				<span aria-hidden="true">◆</span>
				{warned.words} To keep it as it is, press the button again.
			</p>{/if}
		<Buttons main={rule ? 'Save' : 'Add the rule'} {wrong} oncancel={onclose}>
			{#if rule && session.may('admin')}
				{#if sure}
					<button type="button" class="control" onclick={() => void remove()}>
						Yes, delete it for good
					</button>
				{:else}<button type="button" class="control" onclick={() => (sure = true)}>
						Delete
					</button>{/if}
			{/if}
		</Buttons>
	</form>
</Dialog>

<style>
	form {
		display: grid;
		gap: 16px;
	}
	.row {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(180px, 1fr));
		gap: 12px;
		align-items: start;
	}
	.kind {
		margin: 0;
		color: var(--ink-secondary);
	}
	.kind b {
		color: var(--ink);
	}
</style>
