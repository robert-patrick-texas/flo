<script lang="ts">
	/**
	 * The help over the right side of the page. The page stays in use, so a person can read and try it. On a phone it takes the whole
	 * screen. Escape closes it from anywhere on the page: it can lie over what has the focus.
	 */
	import { page } from '$app/state';
	import Icon from '../frame/Icon.svelte';
	import { rooted } from '../root.ts';
	import { helpAt, pathOf } from './all.ts';
	import PageHelp from './PageHelp.svelte';
	import { guideHref } from './texts.ts';

	let { onclose }: { onclose: () => void } = $props();
	const id = $props.id();
	const help = $derived(helpAt(page.route.id) ?? helpAt('/help'));
	let scrolled = $state(0);
	/** The foot of the header, from the top of the page. */
	let head = $state(0);

	function open(node: HTMLDialogElement): () => void {
		const before = document.activeElement;
		head = (document.querySelector('.t-header')?.getBoundingClientRect().bottom ?? 0) + scrollY;
		if (matchMedia('(max-width: 760px)').matches) node.showModal();
		else node.show();
		return () => {
			if (before instanceof HTMLElement && before.isConnected) before.focus();
		};
	}
	function escape(e: KeyboardEvent): void {
		if (e.key !== 'Escape' || e.defaultPrevented || document.querySelector('dialog:modal')) return;
		onclose();
	}
</script>

<svelte:window bind:scrollY={scrolled} onkeydown={escape} />
{#if help}
	<dialog
		{@attach open}
		aria-labelledby={id}
		style:--top="{Math.max(0, head - scrolled)}px"
		oncancel={(e) => {
			e.preventDefault();
			onclose();
		}}
	>
		<header>
			<h2 {id}>Help: {help.title}</h2>
			<button class="icon-button" onclick={onclose}>
				<Icon name="close" /><span class="sr-only">Close</span>
			</button>
		</header>
		<small>It covers the right side of the page. The key ? hides and shows it.</small>
		<PageHelp {help} level={3} />
		<p>
			<a href={rooted(`/help${pathOf(help)}`)} onclick={onclose}>Open as a page</a>
			<a href={rooted('/help')} onclick={onclose}>All help</a>
			<a href={guideHref(help.guide)} target="_blank" rel="noreferrer">Guide</a>
		</p>
	</dialog>
{/if}

<style>
	dialog {
		position: fixed;
		/* Over the page, and below the menus of the header. */
		z-index: 25;
		inset: var(--top) 0 0 auto;
		width: 378px;
		max-width: none;
		height: auto;
		max-height: none;
		margin: 0;
		padding: 12px 20px 24px;
		overflow: auto;
		overscroll-behavior: contain;
		border: 0;
		border-left: 1px solid var(--border);
		border-radius: 0;
		background: var(--surface);
		color: var(--ink);
		box-shadow: var(--shadow);
	}
	header {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 12px;
		margin-right: -6px;
	}
	h2 {
		margin: 0;
		font: 600 17px/24px var(--font-body);
		letter-spacing: 0;
	}
	small {
		color: var(--ink-muted);
		font-size: 12.5px;
	}
	p {
		display: flex;
		flex-wrap: wrap;
		gap: 4px 18px;
		margin: 18px 0 0;
	}
	a {
		min-height: var(--touch);
	}
	@media (max-width: 760px) {
		dialog {
			inset: 0;
			width: 100%;
			border: 0;
		}
		small {
			display: none;
		}
	}
</style>
