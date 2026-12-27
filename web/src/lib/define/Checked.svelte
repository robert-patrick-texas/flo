<script lang="ts">
	/**
	 * A form in two steps. The first press of its button checks the change and shows what it does. Only then the button saves,
	 * and only what was checked: after another edit it checks again.
	 */
	import { tick, type Snippet } from 'svelte';
	import { ApiProblem, type Schema } from '../api/client.ts';
	import Buttons from '../forms/Buttons.svelte';
	import { Wrong } from '../forms/wrong.svelte.ts';
	import Effect from './Effect.svelte';
	import type { Difference } from './facts.ts';

	interface Props {
		/** What the form would send. A check is about this text and no other. */
		text: string;
		/** Nothing to send yet. */
		idle?: boolean;
		check: () => Promise<Schema['Effect']>;
		save: () => Promise<void>;
		/** Someone was faster: take the newest version, and keep what was typed. */
		onnewest?: (() => Promise<void>) | undefined;
		oncancel: () => void;
		differs?: readonly Difference[];
		main?: string;
		fields: Snippet<[wrong: Wrong]>;
	}
	let {
		text,
		idle = false,
		check,
		save,
		onnewest,
		oncancel,
		differs = [],
		main = 'Save',
		fields
	}: Props = $props();
	let wrong = $state.raw(new Wrong());
	let checked = $state.raw<{ text: string; effect: Schema['Effect'] } | null>(null);
	let approved = $state(false);
	let stale = $state(false);
	const effect = $derived(checked?.text === text ? checked.effect : null);

	/** A closed part of the form hides a mistake, and the browser moves no focus into it. */
	function reveal(mistake: Element): void {
		let part = mistake.closest('details');
		while (part) {
			part.open = true;
			part = part.parentElement?.closest('details') ?? null;
		}
	}
	/** Shows each mistake and goes to the first one. false: there is none. */
	function toMistake(node: HTMLFormElement): boolean {
		const all = node.querySelectorAll<HTMLElement>('[aria-invalid="true"], [data-invalid]');
		all.forEach(reveal);
		const [first] = all;
		(first?.matches('[data-invalid]') ? first.querySelector('button') : first)?.focus();
		return first !== undefined;
	}
	async function submit(e: SubmitEvent & { currentTarget: HTMLFormElement }): Promise<void> {
		e.preventDefault();
		const node = e.currentTarget;
		const [sent, seen] = [text, effect];
		wrong = new Wrong();
		stale = false;
		await tick();
		// What the API said is gone now, so this is a mistake in what was typed.
		if (toMistake(node)) return;
		const ok = await wrong.during(async () => {
			try {
				if (seen) return await save();
				approved = false;
				checked = { text: sent, effect: await check() };
			} catch (e) {
				stale = e instanceof ApiProblem && e.problem.code === 'wrong_revision';
				throw e;
			}
		});
		if (ok) return;
		checked = null;
		await tick();
		toMistake(node);
	}
	async function newest(): Promise<void> {
		if (onnewest && (await wrong.during(onnewest))) stale = false;
	}
	/** A second press of a double click, or a key that is held, must not save what nobody has read. */
	const once = (e: MouseEvent | KeyboardEvent): void => {
		const again = e instanceof KeyboardEvent ? e.repeat && e.key === 'Enter' : e.detail > 1;
		if (again && (e.target as Element).closest('button.main, input')) e.preventDefault();
	};
</script>

<form
	onsubmit={submit}
	oninvalidcapture={(e) => reveal(e.target as Element)}
	onclickcapture={once}
	onkeydowncapture={once}
>
	{@render fields(wrong)}
	{#if effect}<Effect {effect} {differs} bind:approved />{/if}
	<Buttons
		main={effect ? main : 'Check'}
		working={effect ? 'Saving' : 'Checking'}
		{wrong}
		disabled={effect ? !!effect.needs_approval && !approved : idle}
		{oncancel}
	>
		{#if stale && onnewest}
			<button type="button" class="control" onclick={newest}>
				Keep my change, on the newest version
			</button>
		{/if}
	</Buttons>
</form>

<style>
	form {
		display: grid;
		gap: 14px;
	}
</style>
