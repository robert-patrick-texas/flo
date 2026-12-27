<script lang="ts">
	/** The plan of an import, and the yes to it: on its page under Admin, and in the window of a list. */
	import { useQueryClient } from '@tanstack/svelte-query';
	import { answer, api, type Schema } from '../api/client.ts';
	import Buttons from '../forms/Buttons.svelte';
	import Check from '../forms/Check.svelte';
	import { Wrong } from '../forms/wrong.svelte.ts';
	import { plural } from '../format.ts';
	import { notices } from '../state/notices.svelte.ts';
	import { session } from '../state/session.svelte.ts';
	import Plan from './Plan.svelte';

	interface Props {
		made: Schema['Import'];
		plan: Schema['ImportPlan'];
		onapplied?: () => void;
	}
	let { made, plan, onapplied }: Props = $props();
	const client = useQueryClient();
	const wrong = new Wrong();
	let edits = $state(false);
	let approved = $state(false);
	const why = $derived(made.needs_approval ?? plan.effect.needs_approval);
	/** A large change needs a second yes, and only an admin can give it. */
	const refused = $derived(!!why && !session.may('admin'));
	const changes = $derived(plan.added + plan.changed + plan.removed);
	const questions = $derived(plan.questions.length);

	async function apply(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		let done: Schema['Import'] | undefined;
		const ok = await wrong.during(async () => {
			done = await answer(
				api.POST('/imports/{id}/apply', {
					params: { path: { id: made.id } },
					body: edits ? { replace_edits: true } : {}
				})
			);
		});
		if (!ok) return;
		if (done?.state === 'applied') {
			const what = [
				...(changes > 0 || !edits ? [plural(changes, 'change')] : []),
				...(edits ? [`${plural(questions, 'edit')} replaced`] : [])
			];
			notices.say(`${made.name} is applied: ${what.join(', ')}.`);
		} else
			notices.say(`flo has not applied ${made.name}. Look at it, then try again.`, { bad: true });
		void client.invalidateQueries();
		onapplied?.();
	}
</script>

<form class="t-panel" onsubmit={apply}>
	{#if refused}
		<p><b>An admin has to import this file.</b> {why}</p>
	{:else}
		{#if why}<Check label="I looked at this. Go on." help={why} bind:checked={approved} />{/if}
		{#if questions > 0}<Check
				label="Replace the edits made in flo too"
				help="Without it, those edits stay and all else is imported."
				bind:checked={edits}
			/>{/if}
		<Buttons
			main="Apply this import"
			working="Applying"
			{wrong}
			disabled={(changes === 0 && !edits) || (!!why && !approved)}
		/>
	{/if}
</form>
<Plan {plan} />

<style>
	form {
		display: grid;
		gap: 12px;
		justify-items: start;
		margin-bottom: 16px;
		padding: 14px 16px;
		border-radius: min(var(--radius-small), 8px);
	}
	p {
		margin: 0;
	}
</style>
