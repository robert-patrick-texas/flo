<script lang="ts">
	import { notices } from '../state/notices.svelte.ts';
	import Icon from './Icon.svelte';
</script>

<div class="notices" role="status">
	{#each notices.list as n (n.id)}
		<div class={['notice', { bad: n.bad }]}>
			<p>
				{#if n.bad}<span aria-hidden="true">▲</span>{/if}
				{n.text}
				{#if n.link && 'run' in n.link}<button class="quiet" onclick={n.link.run}>
						{n.link.text}
					</button>
				{:else if n.link}<a href={n.link.href} data-sveltekit-reload>{n.link.text}</a>{/if}
			</p>
			<button class="icon-button" onclick={() => notices.close(n.id)}>
				<Icon name="close" size={15} /><span class="sr-only">Close this message</span>
			</button>
		</div>
	{/each}
</div>

<style>
	.notices {
		position: fixed;
		z-index: 40;
		right: 16px;
		bottom: 16px;
		display: grid;
		gap: 8px;
		width: min(420px, calc(100vw - 32px));
	}
	.notice {
		display: flex;
		align-items: start;
		gap: 8px;
		padding: 10px 8px 10px 14px;
		border: 1px solid var(--edge-control);
		border-radius: min(var(--radius-small), 8px);
		background: var(--surface);
		box-shadow: var(--shadow);
	}
	.notice.bad {
		border-color: var(--edge-error);
	}
	.bad p {
		color: var(--ink-error);
	}
	p {
		flex: 1;
		margin: 4px 0 0;
	}
</style>
