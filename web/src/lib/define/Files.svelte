<script lang="ts">
	/** The two buttons for CSV: the file as it is now for everyone, and a new one for whoever may change the list. */
	import { answer, api } from '../api/client.ts';
	import { save } from '../csv.ts';
	import { notices } from '../state/notices.svelte.ts';
	let {
		kind,
		onimport
	}: { kind: 'labels' | 'organizations'; onimport?: (() => void) | undefined } = $props();
	let busy = $state(false);
	async function file(): Promise<void> {
		busy = true;
		try {
			const data = (await answer(
				api.GET('/csv/{kind}', { params: { path: { kind } }, parseAs: 'blob' })
			)) as unknown as Blob;
			save(data, `flo-${kind}.csv`);
		} catch (e) {
			notices.say(e instanceof Error ? e.message : 'The file did not come. Try again.', {
				bad: true
			});
		} finally {
			busy = false;
		}
	}
</script>

{#if onimport}<button class="control" onclick={onimport}>Import CSV</button>{/if}
<button class="control" aria-disabled={busy} onclick={() => !busy && void file()}>
	Export CSV
</button>
