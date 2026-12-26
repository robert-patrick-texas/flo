<script lang="ts">
	import { page } from '$app/state';
	import { focus } from '#lib/state/focus.svelte.ts';
</script>

<svelte:head><title>Not found · flo</title></svelte:head>
<main>
	<h1>{page.status === 404 ? 'There is no such page' : 'This page failed'}</h1>
	<p class="lead">
		{page.status === 404
			? 'The address may be old, or a part of it is missing.'
			: 'Load it again. If it stays, look at the log of flo-api.'}
		<a href={focus.href('/explore')}>Go to Explore</a>
	</p>
</main>
