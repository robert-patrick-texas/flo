<script lang="ts">
	/** The page before anybody is signed in: the mark of flo, and one form. */
	import type { Snippet } from 'svelte';
	import Mark from '../frame/Mark.svelte';

	let { children }: { children: Snippet } = $props();
</script>

<main>
	<div class="t-panel card">
		<p class="brand"><Mark size={30} />flo</p>
		{@render children()}
	</div>
	<theme-menu></theme-menu>
</main>

<style>
	main {
		display: grid;
		align-content: center;
		justify-items: center;
		gap: 16px;
		min-height: 100vh;
		padding-block: 32px;
	}
	.card {
		width: min(400px, 100%);
		padding: 28px 28px 30px;
		border-radius: min(var(--radius-small), 10px);
	}
	.brand {
		display: flex;
		align-items: center;
		gap: 9px;
		margin: 0 0 22px;
		font-size: 30px;
		font-weight: 800;
		letter-spacing: -0.03em;
		line-height: 1;
	}
	.card :global(h1) {
		min-height: 0;
		margin-bottom: 16px;
		font-size: 20px;
		line-height: 26px;
	}
	.card :global(form) {
		display: grid;
		gap: 16px;
	}
</style>
