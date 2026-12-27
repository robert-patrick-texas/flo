<script lang="ts">
	/** The title, the ticket and the notes of an investigation: for a new one, and to change one. */
	import Buttons from '#lib/forms/Buttons.svelte';
	import Dialog from '#lib/forms/Dialog.svelte';
	import Field from '#lib/forms/Field.svelte';
	import { Wrong } from '#lib/forms/wrong.svelte.ts';
	import { MOST_NOTE, MOST_TICKET, MOST_TITLE, type Investigation } from './pins.ts';
	import { change, create, inputOf } from './store.svelte.ts';

	interface Props {
		/** Missing: a new one. */
		of?: Investigation;
		ondone?: (x: Investigation) => void;
		onclose: () => void;
	}
	let { of, ondone, onclose }: Props = $props();
	const wrong = new Wrong();
	// The form begins with what was there when it opened.
	// svelte-ignore state_referenced_locally
	const was = of;
	let title = $state(was?.title ?? '');
	let ticket = $state(was?.ticket ?? '');
	let note = $state(was?.note ?? '');
	async function save(): Promise<void> {
		const words = { title: title.trim(), ticket: ticket.trim(), note: note.trim() };
		const done = was
			? await change(was, inputOf(was, words))
			: await create({ ...words, open: true });
		ondone?.(done);
	}
	async function submit(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		if (await wrong.during(save)) onclose();
	}
</script>

<Dialog title={was ? 'Change the investigation' : 'New investigation'} {onclose}>
	<form onsubmit={submit}>
		<Field
			label="What is it about?"
			required
			maxlength={MOST_TITLE}
			placeholder="S14 slow on Friday"
			bind:value={title}
			error={wrong.of('title')}
		/>
		<Field
			label="Ticket"
			maxlength={MOST_TICKET}
			placeholder="INC-1234"
			bind:value={ticket}
			error={wrong.of('ticket')}
		/>
		<Field
			label="Notes"
			rows={8}
			maxlength={MOST_NOTE}
			help="Everyone who signs in can read the title and the notes. Name no watched or threat range in them."
			bind:value={note}
			error={wrong.of('note')}
		/>
		<Buttons main={was ? 'Save' : 'Begin'} {wrong} oncancel={onclose} />
	</form>
</Dialog>

<style>
	form {
		display: grid;
		gap: 16px;
	}
</style>
