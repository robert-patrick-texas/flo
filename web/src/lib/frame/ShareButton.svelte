<script lang="ts">
	/** Makes a short link to what is on the page. The server keeps the selection, so no address stands in the link. */
	import { page } from '$app/state';
	import { untrack } from 'svelte';
	import { answer, api } from '../api/client.ts';
	import { copyText } from '../copy.ts';
	import { focus } from '../state/focus.svelte.ts';
	import Icon from './Icon.svelte';
	import Pop from './Pop.svelte';

	let { exact }: { exact: { from: string; to: string } | null } = $props();
	let open = $state(false);
	let fixed = $state(true);
	let link = $state('');
	let bad = $state('');
	let copied = $state(false);
	let field = $state<HTMLInputElement>();

	$effect(() => {
		const isFixed = fixed;
		// One link for each opening: a page that moves on makes no more of them.
		if (open) untrack(() => void make(isFixed));
	});
	async function make(isFixed: boolean): Promise<void> {
		link = bad = '';
		copied = false;
		const now = focus.ask();
		const time = isFixed && exact ? exact : focus.time;
		try {
			const share = await answer(
				api.POST('/shares', {
					body: {
						page: page.url.pathname,
						focus: { ...now, time },
						exact: isFixed,
						options: { ...focus.options(), total: focus.view.direction === 'total' }
					}
				})
			);
			link = new URL(share.url, location.href).href;
		} catch (e) {
			bad = e instanceof Error ? e.message : 'The link was not made.';
		}
	}
	async function copy(): Promise<void> {
		copied = await copyText(link, field);
	}
</script>

<Pop text="Share" caret={false} bind:open>
	{#snippet icon()}<Icon name="share" size={16} />{/snippet}

	<div class="share">
		<div class="seg small" role="group" aria-label="Time of the link">
			<button aria-pressed={fixed} onclick={() => (fixed = true)}>These exact times</button>
			<button aria-pressed={!fixed} onclick={() => (fixed = false)}>Follow the clock</button>
		</div>
		{#if bad}<p class="bad" role="alert">{bad}</p>{:else}
			<div class="line">
				<input
					readonly
					aria-label="Link"
					value={link}
					placeholder="Making the link"
					bind:this={field}
				/>
				<button class="control" disabled={link === ''} onclick={copy}>
					{copied ? 'Copied' : 'Copy'}
				</button>
			</div>
			<p>People need an account on flo to open it.</p>
		{/if}
	</div>
</Pop>

<style>
	.share {
		display: grid;
		gap: 10px;
		width: min(360px, calc(100vw - 44px));
		padding: 6px;
	}
	.seg button {
		flex: 1;
	}
	.line {
		display: flex;
		gap: 6px;
	}
	input {
		flex: 1;
		min-width: 0;
		height: max(32px, var(--touch));
		padding: 0 8px;
		border: 1px solid var(--edge-control);
		border-radius: 5px;
		background: var(--surface);
		color: var(--ink);
		font-size: 13px;
	}
	p {
		margin: 0;
		color: var(--ink-muted);
		font-size: 12.5px;
	}
	.bad {
		color: var(--ink-error);
	}
</style>
