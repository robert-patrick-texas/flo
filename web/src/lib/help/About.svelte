<script lang="ts">
	/** The ? beside the title of a panel: what it shows, how to read it, and what to do next. */
	import { page } from '$app/state';
	import Pop from '../frame/Pop.svelte';
	import QuestionMark from './QuestionMark.svelte';

	let { title }: { title: string } = $props();
	/** Near the foot of the window the page moves up, once the text has its place and its size. */
	const near = (el: HTMLElement): void =>
		void requestAnimationFrame(() => el.scrollIntoView({ block: 'nearest' }));
</script>

<Pop look="icon-button" label="About {title}" caret={false}>
	{#snippet icon()}<QuestionMark size={17} />{/snippet}
	<div tabindex="-1" data-first>
		<h3>{title}</h3>
		{#await import('./all.ts') then { helpAt, sectionOf }}
			{const s = $derived(sectionOf(helpAt(page.route.id), title))}
			<p><b>Shows:</b> {s?.shows}</p>
			<p><b>Read it:</b> {s?.read}</p>
			<p {@attach near}><b>Do:</b> {s?.do}</p>
		{:catch}
			<p role="alert">The text did not load. Load the page again.</p>
		{/await}
	</div>
</Pop>

<style>
	div {
		width: min(400px, calc(100vw - 42px));
		padding: 8px 9px 9px;
		font-size: 13.5px;
		line-height: 19px;
		outline: none;
	}
	h3 {
		margin: 0;
		font: 600 13.5px/20px var(--font-body);
		letter-spacing: 0;
	}
	p {
		scroll-margin: 28px;
		margin: 6px 0 0;
	}
	b {
		font-weight: 600;
	}
</style>
