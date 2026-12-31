<script lang="ts">
	/**
	 * A form in a window that changes one thing. First the API says what the change would do, and only then it is saved. A
	 * change of the form after that asks again.
	 *
	 *     <Editor title="Change S01" said="S01 is saved." onclose={close} send={(dry) => api.PUT(...)}>
	 *         {#snippet children(wrong)}<Field label="Name" bind:value={name} error={wrong.of('name')} />{/snippet}
	 *     </Editor>
	 */
	import { useQueryClient } from '@tanstack/svelte-query';
	import { tick, type Snippet } from 'svelte';
	import { answer, type Schema } from '../api/client.ts';
	import Buttons from '../forms/Buttons.svelte';
	import Check from '../forms/Check.svelte';
	import Dialog from '../forms/Dialog.svelte';
	import { once } from '../forms/once.ts';
	import { notices } from '../state/notices.svelte.ts';
	import { Change } from './change.svelte.ts';
	import EffectWords from './EffectWords.svelte';
	import UsedBy from './UsedBy.svelte';

	interface Props {
		title: string;
		onclose: () => void;
		/** Sends the change. dry: only to learn what it would do. */
		send: (dry: boolean) => Promise<{ data?: unknown; error?: unknown; response: Response }>;
		/** The route cannot say what it would do, or it does not matter: save at once. */
		plain?: boolean;
		main?: string;
		danger?: boolean;
		/** The message after it. */
		said: string;
		onsaved?: (thing: unknown) => void;
		/** What the form itself finds wrong. The button waits for it. */
		stop?: boolean;
		children?: Snippet<[Change]>;
	}
	let {
		title,
		onclose,
		send,
		plain = false,
		main = 'Save',
		danger = false,
		said,
		onsaved,
		stop = false,
		children
	}: Props = $props();
	const client = useQueryClient();
	const wrong = new Change();
	let effect = $state.raw<Schema['Effect'] | null>(null);
	let approved = $state(false);
	/** Counts what a person typed: an answer about an older form says nothing. */
	let edits = 0;
	let would = $state<HTMLElement>();
	let form = $state<HTMLElement>();
	/** To the first field with a mistake: in a long form it can stand far above the button. */
	async function toMistake(): Promise<void> {
		await tick();
		const field = form?.querySelector<HTMLElement>('[aria-invalid="true"]');
		if (field) field.focus();
		// The button lost the focus while it waited. What is wrong stands above it.
		else if (!form?.contains(document.activeElement))
			form?.querySelector<HTMLElement>('button.main')?.focus();
	}
	const ready = $derived(plain || effect !== null);

	function touched(e: Event): void {
		// The yes to the effect is no change of the form.
		if ((e.target as Element).closest('.yes')) return;
		edits++;
		effect = null;
		approved = false;
	}
	async function submit(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		if (stop) return;
		if (!ready) {
			const before = edits;
			await wrong.during(async () => {
				const said = (await answer(send(true))) as Schema['Effect'];
				if (before === edits) effect = said;
			});
			// Enter in a field sends the form, and now it would save. So the focus goes to what the change does: a key that is
			// held, or pressed twice, saves nothing, and the person who uses the keys reads it next.
			await tick();
			if (effect) would?.focus();
			else await toMistake();
			return;
		}
		let thing: unknown;
		const done = await wrong.during(async () => {
			thing = await answer(send(false));
		});
		if (!done) {
			effect = null;
			return toMistake();
		}
		// A site is a name on the pages of routers too, so everything on the page is asked again.
		void client.invalidateQueries();
		notices.say(said);
		onclose();
		onsaved?.(thing);
	}
</script>

<Dialog {title} {onclose}>
	<form onsubmit={submit} oninput={touched} onchange={touched} bind:this={form} {...once}>
		{@render children?.(wrong)}
		<div class="would" role="status" tabindex="-1" bind:this={would}>
			{#if effect}<EffectWords {effect} />{/if}
		</div>
		{#if effect?.needs_approval}<div class="yes">
				<Check
					label="I looked at this. Go on."
					help={effect.needs_approval}
					bind:checked={approved}
				/>
			</div>{/if}
		<UsedBy refs={wrong.usedBy} title="First take it out of" />
		<Buttons
			main={ready ? main : 'Check'}
			working={ready ? (danger ? 'Deleting' : 'Saving') : 'Checking'}
			{wrong}
			{danger}
			disabled={stop || (effect?.needs_approval !== undefined && !approved)}
			oncancel={onclose}
		/>
	</form>
</Dialog>

<style>
	form {
		display: grid;
		gap: 16px;
	}
	.would:empty {
		display: none;
	}
</style>
