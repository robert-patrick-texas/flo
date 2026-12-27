<script lang="ts">
	/** Someone else saved the same dashboard in the meantime. Nobody's work is lost without a word. */
	import Buttons from '../forms/Buttons.svelte';
	import Dialog from '../forms/Dialog.svelte';
	import { Wrong } from '../forms/wrong.svelte.ts';
	import Waiting from '../frame/Waiting.svelte';
	import { full } from '../time.ts';
	import { useDashboard, type Dashboard } from './boards.svelte.ts';
	import { copyName } from './file.ts';

	interface Props {
		id: number;
		name: string;
		onclose: () => void;
		/** Saves over the newest one. */
		replace: (newest: Dashboard) => Promise<void>;
		copy: (name: string) => Promise<void>;
		reload: () => Promise<void>;
	}
	let { id, name, onclose, replace, copy, reload }: Props = $props();
	const wrong = new Wrong();
	/** What the editor began with is in the cache. The one that is stored now has to come from the server. */
	const theirs = useDashboard(() => id);
	let asked = $state(false);
	$effect(() => {
		if (asked) return;
		asked = true;
		void theirs.refetch();
	});
	const now = $derived(asked && !theirs.isFetching ? theirs.data : undefined);
	const run =
		(what: () => Promise<void>) =>
		async (e: Event): Promise<void> => {
			e.preventDefault();
			if (await wrong.during(what)) onclose();
		};
</script>

<Dialog title="Someone else changed this dashboard" {onclose}>
	{#if now}
		<form onsubmit={run(() => copy(copyName(name)))}>
			<p>
				{now.updated_by ?? 'Someone'} saved it on {full(Date.parse(now.updated_at))}, after you
				began. Your changes are still here.{now.enabled ? '' : ' It is disabled now, and stays so.'}
			</p>
			<Buttons main="Save mine as a copy" {wrong} oncancel={onclose}>
				<button
					type="button"
					class="control"
					disabled={wrong.busy}
					onclick={run(() => replace(now))}
				>
					Save mine over it
				</button>
				<button type="button" class="control" disabled={wrong.busy} onclick={run(reload)}>
					Take theirs, drop mine
				</button>
			</Buttons>
			<p class="small">Saved over, theirs stays among the earlier versions.</p>
		</form>
	{:else if theirs.error}
		<p role="alert">{theirs.error.message}</p>
	{:else}<Waiting rows={2} />{/if}
</Dialog>

<style>
	form {
		display: grid;
		gap: 16px;
	}
	form :global(.control) {
		height: max(36px, var(--touch));
	}
	p {
		margin: 0;
		color: var(--ink-secondary);
	}
	.small {
		font-size: 12.5px;
	}
</style>
