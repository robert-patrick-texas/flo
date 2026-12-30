<script lang="ts">
	/**
	 * One field of a form: its label above it, help under it, and its mistake in its place.
	 *
	 *     <Field label="Name" bind:value={name} error={wrong.of('name')} help="As people say it" />
	 */
	import type { HTMLInputAttributes } from 'svelte/elements';
	interface Props extends Omit<HTMLInputAttributes, 'value'> {
		label: string;
		value?: string;
		help?: string;
		error?: string | undefined;
		/** Several lines. */
		rows?: number;
		/** A choice of a few, in the place of free text. */
		options?: readonly { value: string; name: string }[];
	}
	let { label, value = $bindable(''), help, error, rows, options, ...rest }: Props = $props();
	const id = $props.id();
	const said = $derived(
		[help ? `${id}-help` : '', error ? `${id}-error` : ''].filter(Boolean).join(' ')
	);
	const common = $derived({
		id,
		'aria-invalid': error ? true : undefined,
		'aria-describedby': said === '' ? undefined : said,
		required: rest.required,
		disabled: rest.disabled
	});
</script>

<div class="field">
	<label for={id}>
		{label}{#if !rest.required && !options}<small>, optional</small>{/if}
	</label>
	{#if options}
		<select {...common} bind:value>
			{#each options as o (o.value)}<option value={o.value}>{o.name}</option>{/each}
		</select>
	{:else if rows}
		<textarea {...common} {rows} maxlength={rest.maxlength} bind:value></textarea>
	{:else}
		<input {...rest} {...common} bind:value />
	{/if}
	{#if error}<p id="{id}-error" class="error"><span aria-hidden="true">▲</span> {error}</p>{/if}
	{#if help}<p id="{id}-help">{help}</p>{/if}
</div>

<style>
	.field {
		display: grid;
		gap: 5px;
	}
	label {
		font-size: 13px;
		font-weight: 600;
	}
	small {
		color: var(--ink-muted);
		font-size: 12.5px;
		font-weight: 400;
	}
	input,
	select,
	textarea {
		width: 100%;
		min-height: max(36px, var(--touch));
		padding: 6px 10px;
		border: 1px solid var(--edge-control);
		border-radius: min(var(--radius-small), 7px);
		background: var(--surface);
		color: var(--ink);
	}
	[readonly] {
		background: var(--surface-alt);
	}
	[aria-invalid='true'] {
		border-color: var(--edge-error);
	}
	p {
		margin: 0;
		color: var(--ink-secondary);
		font-size: 12.5px;
		line-height: 18px;
	}
	.error {
		color: var(--ink-error);
	}
</style>
