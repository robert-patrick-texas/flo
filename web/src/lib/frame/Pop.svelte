<script lang="ts">
	/**
	 * A button that opens a small panel below it. It closes with Escape, with a click elsewhere, and when the focus
	 * leaves it. Escape brings the focus back to the button.
	 */
	import { tick, type Snippet } from 'svelte';
	import Icon from './Icon.svelte';

	interface Props {
		/** The words of the button. */
		text?: string;
		/** Or its picture, with `label` for the screen reader. That is its tip too (help/Tip.svelte). */
		icon?: Snippet;
		label?: string;
		/** The class of the button: control, "control bare", icon-button. */
		look?: string;
		/** menu: a list of links and buttons. dialog: anything else. */
		kind?: 'menu' | 'dialog';
		caret?: boolean;
		open?: boolean;
		children: Snippet<[close: () => void]>;
	}
	let {
		text,
		icon,
		label,
		look = 'control',
		kind = 'dialog',
		caret = true,
		open = $bindable(false),
		children
	}: Props = $props();
	const id = $props.id();
	const EDGE = 14;
	let root: HTMLDivElement;
	let button: HTMLButtonElement;
	let panel = $state<HTMLDivElement>();
	let shift = $state(0);
	/** What it may take of the window below its button. */
	let below = $state(0);

	/** Measured first, out of the way: a panel that starts too far right would make the page wider. */
	let placed = $state(false);

	async function toggle(): Promise<void> {
		open = !open;
		placed = false;
		if (!open) return;
		await tick();
		if (!panel) return;
		// It stays inside the window, also on a phone.
		const { left, bottom } = root.getBoundingClientRect();
		below = window.innerHeight - bottom - EDGE;
		const room = document.documentElement.clientWidth - EDGE - panel.offsetWidth;
		shift = Math.max(EDGE, Math.min(left, room)) - left;
		placed = true;
		await tick();
		panel
			.querySelector<HTMLElement>('[data-first], input, a[href], button:not(:disabled), select')
			?.focus({ preventScroll: true });
	}
	function close(): void {
		if (!open) return;
		const inside = root.contains(document.activeElement);
		open = false;
		if (inside) button.focus();
	}
	function key(e: KeyboardEvent): void {
		if (!open) return;
		if (e.key === 'Escape') {
			e.stopPropagation();
			e.preventDefault(); // else the form around it would close too, with all that somebody typed
			close();
			return;
		}
		if (kind !== 'menu' || (e.key !== 'ArrowDown' && e.key !== 'ArrowUp')) return;
		const all = [...(panel?.querySelectorAll<HTMLElement>('a[href], button:not(:disabled)') ?? [])];
		const at = all.indexOf(document.activeElement as HTMLElement);
		all[(at + (e.key === 'ArrowDown' ? 1 : -1) + all.length) % all.length]?.focus();
		e.preventDefault();
	}
</script>

<svelte:window onpointerdown={(e) => open && !root.contains(e.target as Node) && (open = false)} />

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div
	class="pop"
	bind:this={root}
	onkeydown={key}
	onfocusout={(e) => {
		if (open && e.relatedTarget && !root.contains(e.relatedTarget as Node)) open = false;
	}}
>
	<button
		type="button"
		class={look}
		bind:this={button}
		aria-expanded={open}
		aria-controls={open ? id : undefined}
		aria-haspopup={kind === 'dialog' ? 'dialog' : undefined}
		onclick={toggle}
	>
		{@render icon?.()}{text ?? ''}{#if label && !text}<span class="sr-only">
				{label}
			</span>{/if}{#if caret}<Icon name="down" size={14} />{/if}
	</button>
	{#if open}
		<div
			class={['t-popup panel', { measured: !placed }]}
			{id}
			bind:this={panel}
			role={kind === 'dialog' ? 'dialog' : undefined}
			aria-label={kind === 'dialog' ? (text ?? label) : undefined}
			style:left="{placed ? shift : 0}px"
			style:--below="{below}px"
		>
			{@render children(close)}
		</div>
	{/if}
</div>

<style>
	.pop {
		position: relative;
		display: inline-flex;
	}
	.panel {
		position: absolute;
		z-index: 20;
		top: calc(100% + 6px);
		min-width: 180px;
		max-width: calc(100vw - 28px);
		max-height: max(min(70vh, 560px), var(--below, 0px));
		overflow: auto;
		padding: 6px;
		border: 1px solid var(--border);
		border-radius: min(var(--radius-small), 8px);
		/* A shade at the foot says that there is more. The end of the content covers it. */
		background:
			linear-gradient(var(--surface), var(--surface)) bottom / 100% 14px no-repeat local,
			linear-gradient(transparent, color-mix(in srgb, var(--ink) 22%, transparent)) bottom / 100%
				14px no-repeat scroll,
			var(--surface);
		color: var(--ink);
		box-shadow: var(--shadow);
	}
	.panel.measured {
		position: fixed;
		top: 0;
		visibility: hidden;
	}
	/* The rows of a menu, for every menu of flo. */
	.panel :global(.item) {
		display: flex;
		align-items: center;
		gap: 8px;
		width: 100%;
		min-height: max(32px, var(--touch));
		padding: 5px 10px;
		border: 0;
		border-radius: 5px;
		background: none;
		color: var(--ink);
		font-size: 13.5px;
		text-align: left;
		text-decoration: none;
		white-space: nowrap;
	}
	.panel :global(.item:hover),
	.panel :global(.item[aria-current]) {
		background: var(--tint);
	}
	.panel :global(.item[aria-current]),
	.panel :global(.item[aria-pressed='true']) {
		font-weight: 600;
	}
	.panel :global(hr) {
		margin: 6px 4px;
		border: 0;
		border-top: 1px solid var(--border);
	}
</style>
