<script lang="ts">
	/** One dashboard on a wall. It opens with the period of the address, or else with that of the dashboard. */
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { idIn, useDashboard } from '#lib/dashboards/boards.svelte.ts';
	import { AS_NOW, useOpening } from '#lib/dashboards/open.svelte.ts';
	import Said from '#lib/frame/Said.svelte';
	import { troubleOf } from '#lib/frame/states.ts';
	import Waiting from '#lib/frame/Waiting.svelte';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import Screen from '#lib/wall/Screen.svelte';

	const id = $derived(idIn(page.params['id']));
	/** The token opens one dashboard. An admin can have given the screen another token since this address was typed. */
	const own = $derived(session.me?.display ? (session.me.dashboard_id ?? null) : null);
	const elsewhere = $derived(own !== null && own !== id);
	$effect(() => {
		if (elsewhere) void goto(`/wall/${own}`, { replace: true });
	});
	const board = useDashboard(() => (elsewhere ? null : id));
	const d = $derived(board.data?.id === id ? board.data : undefined);
	const opening = useOpening(() => d?.content.focus);
	const back = $derived(
		session.me?.display
			? undefined
			: focus.href(`/dashboards/${id}`, { ...focus.options(), ...AS_NOW })
	);
</script>

<svelte:head><title>{d?.name ?? 'Wall screen'} · flo</title></svelte:head>
{#if id === null}
	<Said height={480} nothing="There is no such dashboard." />
{:else if board.error && !d}
	<Said trouble={troubleOf(board.error)} height={480} again={() => void board.refetch()} />
{:else if opening.failed}<Said trouble={troubleOf(opening.failed)} height={480} />
{:else if d && opening.settled}<Screen of={d} {back} />
{:else}<Waiting height={480} />{/if}
