<script lang="ts">
	/** Turns one thing on or off at once, without a form. */
	interface Props {
		label: string;
		/** The text beside it, when the label stands elsewhere already, as in a table. */
		says?: string;
		checked: boolean;
		disabled?: boolean;
		onturn: () => void;
	}
	let { label, says, checked, disabled = false, onturn }: Props = $props();
</script>

<button
	class="switch"
	type="button"
	role="switch"
	aria-checked={checked}
	aria-label={label}
	aria-disabled={disabled}
	onclick={() => !disabled && onturn()}
>
	<i></i><span aria-hidden="true">{says ?? label}</span>
</button>

<style>
	.switch {
		display: inline-flex;
		align-items: center;
		gap: 8px;
		min-width: 74px;
		min-height: max(28px, var(--touch));
		padding: 0;
		border: 0;
		background: none;
		color: var(--ink);
		font-size: 13px;
	}
	.switch i {
		position: relative;
		width: 34px;
		height: 20px;
		border: 1px solid var(--edge-control);
		border-radius: 10px;
		background: var(--surface);
	}
	.switch i::after {
		position: absolute;
		top: 3px;
		left: 3px;
		width: 12px;
		height: 12px;
		border-radius: 50%;
		background: var(--ink-muted);
		content: '';
	}
	.switch[aria-checked='true'] i {
		border-color: var(--action);
		background: var(--action);
	}
	.switch[aria-checked='true'] i::after {
		left: 17px;
		background: var(--on-brand);
	}
</style>
