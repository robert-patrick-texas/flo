<script lang="ts">
	/** The two fields that every definition begins with. */
	import Field from '../forms/Field.svelte';
	import type { Wrong } from '../forms/wrong.svelte.ts';
	interface Props {
		name: string;
		note: string | undefined;
		wrong: Wrong;
		help?: string;
	}
	let { name = $bindable(), note = $bindable(), wrong, help }: Props = $props();
</script>

<Field
	label="Name"
	required
	maxlength={80}
	autocomplete="off"
	bind:value={name}
	error={wrong.of('name')}
	{...help ? { help } : {}}
/>
<Field
	label="Note"
	rows={2}
	maxlength={1000}
	bind:value={() => note ?? '', (text) => (note = text)}
	error={wrong.of('note')}
/>
