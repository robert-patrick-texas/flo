<script lang="ts">
	/** The title and the note of one pin. Its numbers never change. */
	import Buttons from '#lib/forms/Buttons.svelte';
	import Dialog from '#lib/forms/Dialog.svelte';
	import Field from '#lib/forms/Field.svelte';
	import { Wrong } from '#lib/forms/wrong.svelte.ts';
	import { MOST_PIN_NOTE, MOST_TITLE, type Pin } from './pins.ts';

	interface Props {
		pin: Pin;
		save: (words: { title: string; note: string }) => Promise<void>;
		onclose: () => void;
	}
	let { pin, save, onclose }: Props = $props();
	const wrong = new Wrong();
	// svelte-ignore state_referenced_locally
	let title = $state(pin.title);
	// svelte-ignore state_referenced_locally
	let note = $state(pin.note ?? '');
	async function submit(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		if (await wrong.during(() => save({ title: title.trim(), note: note.trim() }))) onclose();
	}
</script>

<Dialog title="Change the words of this chart" {onclose}>
	<form onsubmit={submit}>
		<Field label="Title" required maxlength={MOST_TITLE} bind:value={title} />
		<Field
			label="Note"
			rows={6}
			maxlength={MOST_PIN_NOTE}
			help="What does it show? Everyone who signs in can read the title and the note. Name no watched or threat range in them."
			bind:value={note}
		/>
		<Buttons main="Save" {wrong} oncancel={onclose} />
	</form>
</Dialog>

<style>
	form {
		display: grid;
		gap: 16px;
	}
</style>
