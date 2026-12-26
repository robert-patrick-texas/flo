<!-- Stands here until web-base builds the frame: it shows that the build, the themes and the API fit together. -->
<script lang="ts">
	import { answer, api, type Schema } from '#lib/api/client.ts';

	let status = $state<Schema['Status']>();
	let problem = $state('');
	answer(api.GET('/status')).then(
		(s) => (status = s),
		(e: Error) => (problem = e.message)
	);
</script>

<main>
	<h1>flo</h1>
	{#if status}
		<p>{status.routers_reporting} of {status.routers_expected} routers report.</p>
	{:else if problem}
		<p role="alert">{problem}</p>
	{:else}
		<p>Loading</p>
	{/if}
</main>
