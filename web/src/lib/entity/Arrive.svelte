<script lang="ts">
	/**
	 * /hosts/192.0.2.77 leads to /hosts with a key, in its place: no address of a host stays in the address of a page (own.ts).
	 * It waits for the session, because the private terms of a tab begin with it.
	 */
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import Waiting from '../frame/Waiting.svelte';
	import { rooted } from '../root.ts';
	import * as own from '../state/own.ts';
	import { held } from './thing.ts';

	let { path }: { path: '/hosts' | '/servers' } = $props();
	$effect(() => {
		const address = page.params['address'] ?? '';
		const to = rooted(path);
		void goto(held(page.url, to, 'host', address, own.keep, own.find) ?? to, { replace: true });
	});
</script>

<main><Waiting height={320} /></main>
