<script lang="ts">
	/** Around each page of Admin: the menu of its pages, and nothing at all for those who are no admins. */
	import type { Snippet } from 'svelte';
	import { page } from '$app/state';
	import { isDemo, isHere, nameOfPage, SECTIONS } from '#lib/admin/sections.ts';
	import Pop from '#lib/frame/Pop.svelte';
	import Said from '#lib/frame/Said.svelte';
	import { pathIn, rooted } from '#lib/root.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { session } from '#lib/state/session.svelte.ts';

	let { children }: { children: Snippet } = $props();
	const here = $derived(pathIn(page.url.pathname));
</script>

{#snippet links(look: string, close?: () => void)}
	{#each SECTIONS as s (s.name)}
		<p>{s.name}</p>
		{#each s.pages as p (p.href)}
			<a
				class={look}
				href={focus.href(p.href)}
				aria-current={isHere(here, p.href) ? 'page' : undefined}
				onclick={close}
			>
				{p.name}
			</a>
		{/each}
	{/each}
{/snippet}

{#if session.may('admin')}
	<main>
		<div class="fold">
			<Pop kind="menu" text="Admin: {nameOfPage(here)}">
				{#snippet children(close)}<nav aria-label="Admin">
						{@render links('item', close)}
					</nav>{/snippet}
			</Pop>
		</div>
		<nav class="side" aria-label="Admin">{@render links('link')}</nav>
		<div class="content">
			{#if session.version?.demo && isDemo(here)}
				<p class="demo t-attention">
					This is the demo network. What you add or change here goes away with it.
					<a href={rooted('/welcome')}>Show my own network</a>
				</p>
			{/if}
			{@render children()}
		</div>
	</main>
{:else}
	<main class="refused">
		<Said
			height={320}
			trouble={{
				refused: true,
				title: 'Only admins can open this page.',
				next: 'An admin can give you this role, under Admin, Users.'
			}}
		/>
	</main>
{/if}

<style>
	main:not(.refused) {
		display: grid;
		grid-template-columns: 176px minmax(0, 1fr);
		gap: 0 32px;
		align-items: start;
	}
	.content {
		min-width: 0;
	}
	.demo {
		margin: 0 0 16px;
		padding: 9px 14px;
		border: 1px solid var(--edge-attention);
		border-radius: min(var(--radius-small), 8px);
		background: var(--fill-attention);
		color: var(--ink-attention);
		font-size: 13.5px;
	}
	.demo a {
		color: inherit;
		font-weight: 600;
	}
	.fold {
		display: none;
	}
	.side {
		position: sticky;
		top: 16px;
		display: grid;
		gap: 1px;
		max-height: calc(100vh - 32px);
		overflow-y: auto;
	}
	nav p {
		margin: 14px 0 3px;
		padding: 0 10px;
		color: var(--ink-muted);
		font-size: 12px;
	}
	nav p:first-child {
		margin-top: 0;
	}
	.link {
		padding: 5px 10px;
		border-radius: var(--corner);
		color: var(--ink-secondary);
		text-decoration: none;
	}
	.link:hover {
		background: var(--tint);
		color: var(--ink);
	}
	.link[aria-current] {
		background: var(--tint);
		color: var(--ink);
		font-weight: 600;
	}
	@media (max-width: 1080px) {
		main:not(.refused) {
			grid-template-columns: minmax(0, 1fr);
		}
		.side {
			display: none;
		}
		.fold {
			display: block;
			margin-bottom: 14px;
		}
	}
</style>
