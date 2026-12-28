<script lang="ts">
	/**
	 * Makes a short link to what is on the page. The server keeps the selection, so no address stands in the link. A link that
	 * follows the clock has the whole period: a part of it is a fixed time.
	 */
	import { page } from '$app/state';
	import { untrack } from 'svelte';
	import { answer, api } from '../api/client.ts';
	import { copyText } from '../copy.ts';
	import { pathIn, rooted } from '../root.ts';
	import { focus } from '../state/focus.svelte.ts';
	import Icon from './Icon.svelte';
	import Pop from './Pop.svelte';

	/** The times on show. null: the answer for the chosen period is not here yet. */
	let { exact }: { exact: { from: string; to: string } | null } = $props();
	const MOST = 20;
	let open = $state(false);
	let fixed = $state(true);
	let link = $state('');
	let bad = $state('');
	let copied = $state(false);
	let field = $state<HTMLInputElement>();
	/** The links by what they show. The same view needs no second one. */
	// eslint-disable-next-line svelte/prefer-svelte-reactivity -- only make() reads it
	const made = new Map<string, string>();
	/** What the field is waiting for: a slower answer to an earlier choice is not shown. */
	let wanted = '';

	/** Two exact times follow no clock, whatever was chosen for the link before. */
	const still = $derived(focus.view.whole.from !== undefined);
	const isFixed = $derived(fixed || still);
	const ready = $derived(open && (!isFixed || exact !== null));
	$effect(() => {
		void isFixed;
		link = bad = '';
		copied = false;
		// One link for each opening: a page that moves on makes no more of them.
		if (ready) untrack(() => void make());
	});
	async function make(): Promise<void> {
		const body = {
			page: pathIn(page.url.pathname),
			focus: { ...focus.ask(), time: isFixed && exact ? exact : focus.view.whole },
			exact: isFixed,
			options: { ...focus.options(), total: focus.view.direction === 'total' }
		};
		const key = (wanted = JSON.stringify(body));
		link = made.get(key) ?? '';
		if (link) return;
		try {
			const share = await answer(api.POST('/shares', { body }));
			const url = new URL(rooted(share.url), location.href).href;
			if (made.size >= MOST) made.clear();
			made.set(key, url);
			if (key === wanted) link = url;
		} catch (e) {
			if (key === wanted) bad = e instanceof Error ? e.message : 'The link was not made.';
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
			<button aria-pressed={isFixed} onclick={() => (fixed = true)}>These exact times</button>
			<button aria-pressed={!isFixed} disabled={still} onclick={() => (fixed = false)}>
				Follow the clock
			</button>
		</div>
		{#if still}<p>This period is exact, so its link is too.</p>{/if}
		{#if bad}<p class="bad" role="alert">{bad}</p>{:else}
			<div class="line">
				<input
					readonly
					aria-label="Link"
					value={link}
					placeholder={ready ? 'Making the link' : 'Waiting for the times of this period'}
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
