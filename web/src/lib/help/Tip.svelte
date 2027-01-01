<script lang="ts">
	/**
	 * The tip of what the pointer rests on, or what the Tab key came to: one for the whole page, over any window. It has the text of
	 * data-tip, or what terms.ts says of a button with an icon only, or else the name of that button. It is the description of its button
	 * for a screen reader, and stands beside it, inside the window. A finger gets none.
	 */
	import { tick } from 'svelte';
	import { tipOf } from './terms.ts';

	const WAIT = 500;
	const EDGE = 8;
	const id = $props.id();
	let box: HTMLDivElement;
	let of = $state.raw<HTMLElement | null>(null);
	let text = $state('');
	let left = $state(0);
	let top = $state(0);
	let timer: ReturnType<typeof setTimeout> | undefined;
	/** Where the pointer was pressed last. What opens there is not explained until the pointer moves. */
	let pressed = '';
	/** The Tab key was the last one. A focus that the page moves by itself needs no tip. */
	let tabbed = false;
	const at = (e: PointerEvent): string => `${e.clientX},${e.clientY}`;

	/** A button that has a title of its own shows that one, and one whose menu is open needs none. */
	function find(target: EventTarget | null): [HTMLElement, string, string] | undefined {
		if (!(target instanceof Element)) return undefined;
		const el = target.closest<HTMLElement>('[data-tip], .icon-button, .icon');
		if (!el || el.title || el.ariaExpanded === 'true') return undefined;
		const said =
			el.getAttribute('aria-label') ?? el.querySelector('.sr-only, .word')?.textContent ?? '';
		const name = said.replace(/:\s[^]*$/, '').trim();
		const tip = el.dataset['tip'] ?? tipOf(name) ?? name;
		return tip ? [el, tip, name] : undefined;
	}
	function hide(): void {
		clearTimeout(timer);
		if (!of) return;
		if (of.getAttribute('aria-describedby') === id) of.removeAttribute('aria-describedby');
		of = null;
		box.hidePopover();
	}
	async function show([el, tip, name]: [HTMLElement, string, string]): Promise<void> {
		hide();
		if (!el.isConnected) return;
		[of, text] = [el, tip];
		// The name says it already where there is nothing more to say.
		if (tip !== name && !el.hasAttribute('aria-describedby'))
			el.setAttribute('aria-describedby', id);
		box.showPopover();
		await tick();
		place();
	}
	/** Below it, or above it where there is no room. */
	function place(): void {
		if (!of) return;
		if (!of.isConnected) return hide();
		const its = of.getBoundingClientRect();
		const room = document.documentElement.clientWidth - EDGE - box.offsetWidth;
		left = Math.max(EDGE, Math.min(its.left + (its.width - box.offsetWidth) / 2, room));
		top = its.bottom + box.offsetHeight > innerHeight ? its.top - box.offsetHeight : its.bottom;
	}
	function over(e: PointerEvent): void {
		if (e.pointerType === 'touch' || box.contains(e.target as Node)) return;
		const next = find(e.target);
		if (next && next[0] === of) return;
		hide();
		if (next && at(e) !== pressed) timer = setTimeout(() => void show(next), WAIT);
	}
	function press(e: PointerEvent): void {
		pressed = at(e);
		tabbed = false;
		hide();
	}
	/** Before anything else on the page: Escape closes the tip, and what lies below it stays. */
	function key(e: KeyboardEvent): void {
		tabbed = e.key === 'Tab';
		if (of && e.key === 'Escape') {
			e.preventDefault();
			e.stopPropagation();
		}
		hide();
	}
	function came(e: FocusEvent): void {
		const next = tabbed && find(e.target);
		if (next) void show(next);
	}
</script>

<svelte:window onkeydowncapture={key} onscrollcapture={place} onresize={place} />
<svelte:document
	onpointerover={over}
	onpointerdowncapture={press}
	onpointerleave={hide}
	onfocusin={came}
	onfocusout={hide}
/>
<div {id} role="tooltip" popover="manual" bind:this={box} style:left="{left}px" style:top="{top}px">
	<p>{text}</p>
</div>

<style>
	/* The room between the tip and its button belongs to the tip, so that the pointer can go there. */
	div {
		inset: auto;
		margin: 0;
		padding: 6px 0;
		overflow: visible;
		border: 0;
		background: none;
	}
	p {
		width: max-content;
		max-width: min(300px, calc(100vw - 16px));
		margin: 0;
		padding: 5px 10px;
		border: 1px solid var(--border);
		border-radius: min(var(--radius-small), 6px);
		background: var(--surface);
		color: var(--ink);
		font: 400 12.5px/18px var(--font-body);
		box-shadow: var(--shadow);
	}
</style>
