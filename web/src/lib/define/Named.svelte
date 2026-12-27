<script lang="ts">
	/** The two fields that every definition begins with. */
	import Field from '../forms/Field.svelte';
	import type { Wrong } from '../forms/wrong.svelte.ts';
	interface Props {
		name: string;
		note: string | undefined;
		wrong: Wrong;
	}
	let { name = $bindable(), note = $bindable(), wrong }: Props = $props();
</script>

<Field
	label="Name"
	required
	maxlength={80}
	autocomplete="off"
	bind:value={name}
	error={wrong.of('name')}
/>
<Field
	label="Note"
	rows={2}
	maxlength={1000}
	bind:value={() => note ?? '', (text) => (note = text)}
	error={wrong.of('note')}
/>
