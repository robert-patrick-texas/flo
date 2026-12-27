<script lang="ts">
	/** Finds in a list. The list is asked when the typing stops. */
	interface Props {
		label: string;
		value?: string;
	}
	let { label, value = $bindable('') }: Props = $props();
	const PAUSE = 250;
	let timer: ReturnType<typeof setTimeout> | undefined;
	function typed(e: Event & { currentTarget: HTMLInputElement }): void {
		const text = e.currentTarget.value.trim();
		clearTimeout(timer);
		timer = setTimeout(() => (value = text), PAUSE);
	}
	$effect(() => () => clearTimeout(timer));
</script>

<label>
	<span class="sr-only">{label}</span>
	<input type="search" placeholder={label} {value} maxlength="200" oninput={typed} />
</label>

<style>
	label {
		flex: 0 1 280px;
		min-width: 160px;
	}
	input {
		width: 100%;
		height: max(32px, var(--touch));
		padding: 0 10px;
		border: 1px solid var(--edge-control);
		border-radius: var(--corner);
		background: var(--surface);
		color: var(--ink);
		font-size: 13.5px;
	}
	input::placeholder {
		color: var(--ink-muted);
		opacity: 1;
	}
</style>
