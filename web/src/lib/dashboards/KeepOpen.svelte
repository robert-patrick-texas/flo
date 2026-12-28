<script lang="ts">
	/**
	 * Keeps the person signed in while a dashboard is open, as on a wall. Without it a page that nobody touches signs out. A session
	 * has an end in any case, and that stands beside the switch.
	 */
	import { api, presence, THERE } from '../api/client.ts';
	import Switch from '../forms/Switch.svelte';
	import { stay, stays } from '../state/own.ts';
	import { session } from '../state/session.svelte.ts';
	import { at } from '../time.ts';

	let on = $state(stays());
	$effect(() => {
		stay(on);
		if (!on) return;
		presence.stays = true;
		// The charts of a period that is over ask for nothing more.
		const timer = setInterval(() => void api.GET('/session').catch(() => undefined), THERE);
		return () => {
			presence.stays = false;
			clearInterval(timer);
		};
	});
</script>

<div class="keep">
	<Switch label="Keep open" checked={on} onturn={() => (on = !on)} />
	{#if on && session.me}<small>until {at(session.me.expires_at)}</small>{/if}
</div>

<style>
	.keep {
		display: flex;
		align-items: center;
		gap: 8px;
	}
	small {
		color: var(--ink-secondary);
	}
</style>
