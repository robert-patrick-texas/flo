<script lang="ts" generics="V">
	/**
	 * Several values in one field, such as ranges or ports. It says at once what is wrong. A form with such a mistake is not
	 * sent: Edit.svelte looks for `aria-invalid`.
	 */
	import { untrack } from 'svelte';
	import Field from '../forms/Field.svelte';

	interface Props {
		label: string;
		value: V[] | undefined;
		read: (text: string) => { values: V[]; mistake?: string; better?: V[] };
		write?: (value: V) => string;
		help?: string;
		error?: string | undefined;
		rows?: number;
		required?: boolean;
		placeholder?: string;
	}
	let {
		label,
		value = $bindable(),
		read,
		write = String,
		help,
		error,
		rows,
		required = false,
		placeholder
	}: Props = $props();
	const join = $derived((all: readonly V[]) => all.map(write).join(rows ? '\n' : ', '));
	let text = $state(untrack(() => join(value ?? [])));
	/** Read once for each key: a label can have thousands of ranges. */
	let found = $state.raw(untrack(() => read(text)));
	/** What the API said is about the text that was sent. */
	let sent = $state.raw({ text: '', error: '' });
	$effect(() => {
		if (error) sent = { text: untrack(() => text), error };
	});
	function type(next: string): void {
		text = next;
		found = read(next);
		value = found.values;
	}
</script>

<div class={{ mono: rows }}>
	<Field
		{label}
		{rows}
		{required}
		{placeholder}
		autocomplete="off"
		spellcheck={false}
		{...help ? { help } : {}}
		error={found.mistake ?? (error && sent.text === text ? error : undefined)}
		bind:value={() => text, type}
	/>
	{#if found.better}
		{const better = $derived(found.better)}
		<button type="button" class="quiet" onclick={() => type(join(better))}>
			Take what flo suggests
		</button>
	{/if}
</div>

<style>
	div {
		display: grid;
		justify-items: stretch;
		gap: 4px;
	}
	.quiet {
		justify-self: start;
	}
	.mono :global(textarea) {
		font-family: var(--font-mono, ui-monospace, monospace);
		font-size: 13px;
	}
</style>
