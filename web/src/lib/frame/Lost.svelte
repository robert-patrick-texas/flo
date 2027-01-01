<script lang="ts">
	/** What the address of a page asks for and this tab cannot show. */
	import { focus } from '../state/focus.svelte.ts';
	import { MOST_TERMS } from '../state/terms.ts';
</script>

{#if focus.view.lost}
	<p role="alert">
		<span aria-hidden="true">●</span> A part of this selection is not here. An address or a host
		stays in the tab where it was chosen. Type it again, or ask for a shared link.
		<button class="quiet" onclick={() => focus.forget()}>Go on without it</button>
	</p>
{/if}
{#if focus.view.cut}
	<p role="alert">
		<span aria-hidden="true">●</span> This address has more than {MOST_TERMS} terms. Only the first
		{MOST_TERMS}
		count.
	</p>
{/if}

<style>
	p {
		margin: 8px 0 0;
		color: var(--ink-warning);
		font-size: 13px;
	}
</style>
