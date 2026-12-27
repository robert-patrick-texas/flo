<script lang="ts">
	/** The short help of the page, behind one button in the header. */
	import { page } from '$app/state';
	import Pop from '../frame/Pop.svelte';
	import { guideHref, helpFor } from './texts.ts';

	const help = $derived(helpFor(page.route.id));
</script>

{#if help}
	<Pop label="Help" look="icon" caret={false}>
		{#snippet icon()}<span class="mark" aria-hidden="true">?</span>{/snippet}
		{#snippet children(close)}
			<div class="help">
				<h2>{help.title}</h2>
				<p>{help.what}</p>
				{#if help.tips.length > 0}
					<ul>
						{#each help.tips as tip (tip)}<li>{tip}</li>{/each}
					</ul>
				{/if}
				<a href={guideHref(help.guide)} target="_blank" rel="noreferrer" onclick={close}>
					More in the guide
				</a>
			</div>
		{/snippet}
	</Pop>
{/if}

<style>
	.mark {
		display: grid;
		place-items: center;
		width: 19px;
		height: 19px;
		border: 1.7px solid currentColor;
		border-radius: 50%;
		font-size: 12.5px;
		line-height: 1;
		font-weight: 700;
	}
	.help {
		width: min(340px, calc(100vw - 60px));
		padding: 8px 10px 10px;
	}
	h2 {
		margin: 0;
		font-size: 15px;
		line-height: 20px;
		font-weight: 600;
	}
	p {
		margin: 4px 0 0;
		color: var(--ink-secondary);
	}
	ul {
		display: grid;
		gap: 6px;
		margin: 10px 0 12px;
		padding-left: 18px;
	}
	a {
		display: inline-block;
		margin-top: 8px;
		min-height: var(--touch);
	}
</style>
