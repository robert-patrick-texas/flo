<script lang="ts">
	/**
	 * What stands above a panel in the editor: a handle to move it, its buttons, and a corner that changes its size. The arrow
	 * keys do on the handle and on the corner what a drag does, and the buttons need neither.
	 */
	import { tick } from 'svelte';
	import Icon from '../frame/Icon.svelte';
	import type { Arrange } from './arrange.svelte.ts';
	import type { Draft } from './draft.svelte.ts';
	import type { Panel } from './looks.ts';
	import { COLUMNS } from './panels.ts';

	interface Props {
		panel: Panel;
		/** Its place, from 0. */
		at: number;
		draft: Draft;
		arrange: Arrange;
		board: HTMLElement | undefined;
	}
	let { panel: p, at, draft, arrange, board }: Props = $props();
	let bar: HTMLElement;
	const count = $derived(draft.panels.length);
	const open = $derived(draft.chosen === p.id);

	/** A panel that moves in the page loses the focus of the keyboard. It gets it back. */
	async function keep(what: string, change: () => void): Promise<void> {
		change();
		await tick();
		bar.querySelector<HTMLElement>(`[data-part="${what}"]`)?.focus();
	}
	const move = (to: number, part: string): void => void keep(part, () => draft.move(p.id, to));
	function moveKey(e: KeyboardEvent): void {
		const by = { ArrowUp: -1, ArrowLeft: -1, ArrowDown: 1, ArrowRight: 1 }[e.key];
		if (by === undefined) return;
		e.preventDefault();
		move(at + by, 'move');
	}
	function sizeKey(e: KeyboardEvent): void {
		const by = { ArrowUp: [0, -1], ArrowLeft: [-1, 0], ArrowDown: [0, 1], ArrowRight: [1, 0] }[
			e.key
		];
		if (!by) return;
		e.preventDefault();
		draft.resize(p.id, p.width + (by[0] ?? 0), p.height + (by[1] ?? 0), 'key');
	}
</script>

<div class="bar" role="group" aria-label="Panel {at + 1}: {p.title}" bind:this={bar}>
	<button
		class="move"
		data-part="move"
		onpointerdown={(e) =>
			arrange.move(
				e,
				p.id,
				draft.panels.map((x) => x.id),
				(to) => draft.move(p.id, to)
			)}
		onkeydown={moveKey}
	>
		<span aria-hidden="true">⠿</span>
		<span class="sr-only">
			Move {p.title}, place {at + 1} of {count}. The arrow keys move it.
		</span>
	</button>
	<button
		class="icon-button"
		data-part="earlier"
		aria-disabled={at === 0}
		onclick={() => move(at - 1, 'earlier')}
	>
		<Icon name="left" size={15} /><span class="sr-only">Move {p.title} forward</span>
	</button>
	<button
		class="icon-button"
		data-part="later"
		aria-disabled={at === count - 1}
		onclick={() => move(at + 1, 'later')}
	>
		<Icon name="right" size={15} /><span class="sr-only">Move {p.title} back</span>
	</button>
	<span class="end">
		<button
			class="quiet"
			data-part="change"
			aria-pressed={open}
			onclick={() => (draft.chosen = open ? null : p.id)}
		>
			Change<span class="sr-only">{p.title}</span>
		</button>
		<button class="quiet" aria-disabled={draft.full} onclick={() => draft.copy(p.id)}>
			Copy<span class="sr-only">{p.title}</span>
		</button>
		<button class="quiet" onclick={() => draft.remove(p.id)}>
			Remove<span class="sr-only">{p.title}</span>
		</button>
	</span>
</div>
<button
	class="corner"
	onpointerdown={(e) =>
		board && arrange.resize(e, p.id, p.width, p.height, board, (w, h) => draft.resize(p.id, w, h))}
	onkeydown={sizeKey}
>
	<span class="sr-only">
		Size of {p.title}: {p.width} of {COLUMNS} columns, {p.height} steps high. The arrow keys change it.
	</span>
</button>

<style>
	.bar {
		display: flex;
		align-items: center;
		gap: 2px;
		height: var(--bar);
		padding-bottom: 4px;
	}
	.move {
		min-width: max(30px, var(--touch));
		height: max(28px, var(--touch));
		border: 0;
		border-radius: 5px;
		background: none;
		color: var(--ink-secondary);
		cursor: grab;
		font-size: 16px;
		line-height: 1;
		touch-action: none;
	}
	.move:hover {
		background: var(--tint);
	}
	.move:active {
		cursor: grabbing;
	}
	.end {
		display: flex;
		margin-left: auto;
	}
	.quiet[aria-pressed='true'] {
		background: var(--tint);
		font-weight: 600;
	}
	.quiet[aria-disabled='true'] {
		opacity: 0.55;
	}
	.corner {
		position: absolute;
		z-index: 2;
		right: 0;
		bottom: 16px;
		width: 24px;
		height: 24px;
		padding: 0;
		border: 0;
		background: linear-gradient(
			135deg,
			transparent 55%,
			var(--ink-muted) 55% 60%,
			transparent 60% 70%,
			var(--ink-muted) 70% 75%,
			transparent 75%
		);
		cursor: nwse-resize;
		touch-action: none;
	}
	.corner:hover {
		background-color: var(--tint);
	}
	/* One column has no width to choose. The form still has it. */
	@media (max-width: 1080px) {
		.corner {
			display: none;
		}
	}
</style>
