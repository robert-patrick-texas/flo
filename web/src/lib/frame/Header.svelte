<script lang="ts">
	/** The one row above every page: the pages, open alerts, the theme, and who is signed in. */
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { tick } from 'svelte';
	import { NONE_HERE, UNCHECKED, unchecked } from '../alerts/alerts.ts';
	import { useStatus } from '../ask/ask.ts';
	import { plural } from '../format.ts';
	import HelpButton from '../help/HelpButton.svelte';
	import type HelpPanel from '../help/HelpPanel.svelte';
	import Tip from '../help/Tip.svelte';
	import { pathIn, rooted } from '../root.ts';
	import { focus } from '../state/focus.svelte.ts';
	import { notices } from '../state/notices.svelte.ts';
	import { session } from '../state/session.svelte.ts';
	import Icon from './Icon.svelte';
	import Mark from './Mark.svelte';
	import { isAt, isGroup, PAGES, type PageLink } from './pages.ts';
	import Pop from './Pop.svelte';

	const status = useStatus();
	/** undefined: not known. The number from before a failure can be too low by now. */
	const open = $derived(status.error ? undefined : status.data?.alerts_open);
	const blind = $derived(unchecked(status.data));
	const mine = (p: PageLink): boolean => session.may(p.role ?? 'read-only');
	const pages = $derived(PAGES.filter((p) => isGroup(p) || mine(p)));
	const at = $derived((href: string) =>
		isAt(pathIn(page.url.pathname), href) ? 'page' : undefined
	);

	/** The help of the page, while it is open. Its texts load with it. */
	let Help = $state.raw<typeof HelpPanel | null>(null);
	let helpButton: HelpButton;
	async function toggleHelp(): Promise<void> {
		if (!Help) {
			try {
				Help = (await import('../help/HelpPanel.svelte')).default;
			} catch {
				notices.say('The help did not load. Load the page again.', { bad: true });
			}
			return;
		}
		Help = null;
		await tick();
		// The focus is back where it was. When that is gone, it goes to the button.
		if (document.activeElement === document.body) helpButton.focus();
	}
	async function signOut(): Promise<void> {
		try {
			await session.signOut();
			await goto(rooted('/login'));
		} catch (e) {
			notices.say(e instanceof Error ? e.message : 'Signing out failed.', { bad: true });
		}
	}
</script>

{#snippet links(close: () => void)}
	{#each pages as p (p.name)}
		{#if isGroup(p)}
			<p class="group">{p.name}</p>
			{#each p.pages as q (q.href)}
				<a class="item in" href={focus.href(q.href)} aria-current={at(q.href)} onclick={close}>
					{q.name}
				</a>
			{/each}
		{:else}
			<a class="item" href={focus.href(p.href)} aria-current={at(p.href)} onclick={close}>
				{p.name}
			</a>
		{/if}
	{/each}
{/snippet}

<header class="t-header">
	<div class="narrow">
		<Pop kind="menu" label="Pages" look="icon" caret={false}>
			{#snippet icon()}<Icon name="menu" />{/snippet}
			{#snippet children(close)}<nav aria-label="Pages">{@render links(close)}</nav>{/snippet}
		</Pop>
	</div>
	<a class="brand" href={focus.href('/explore')}>
		<Mark /><span>flo</span><span class="sr-only">, home</span>
	</a>
	<nav class="wide" aria-label="Pages">
		{#each pages as p (p.name)}
			{#if isGroup(p)}
				<Pop
					kind="menu"
					text={p.name}
					look={'t-tab' + (p.pages.some((q) => at(q.href)) ? ' t-current' : '')}
				>
					{#snippet children(close)}
						{#each p.pages as q (q.href)}
							<a class="item" href={focus.href(q.href)} aria-current={at(q.href)} onclick={close}>
								{q.name}
							</a>
						{/each}
					{/snippet}
				</Pop>
			{:else}
				<a class="t-tab" href={focus.href(p.href)} aria-current={at(p.href)}>{p.name}</a>
			{/if}
		{/each}
	</nav>
	{#if session.version?.demo && session.may('admin')}
		<a class="demo" href={rooted('/welcome')}>Demo network</a>
	{:else if session.version?.demo}<span class="demo">Demo network</span>{/if}
	<a class="icon bell" href={focus.href('/alerts')} title={blind ? UNCHECKED : 'Alerts'}>
		<Icon name="bell" />{#if (open !== 0 || blind) && !status.isPending}<b aria-hidden="true">
				{!open ? '?' : open > 99 ? '99+' : open}
			</b>{/if}<span class="sr-only">
			{#if open === undefined}The number of open alerts is not known{:else if open > 0}{plural(
					open,
					'open alert'
				)}{blind ? `. ${UNCHECKED}` : ''}{:else if blind}{UNCHECKED}{:else}{session.may('operator')
					? 'No open alerts'
					: NONE_HERE}{/if}
		</span>
	</a>
	<HelpButton bind:this={helpButton} open={Help !== null} ontoggle={toggleHelp} />
	<theme-menu></theme-menu>
	<Pop kind="menu" label="Account" look="icon" caret={false}>
		{#snippet icon()}<Icon name="person" />{/snippet}
		{#snippet children(close)}
			<p class="me"><b>{session.me?.name}</b><small>{session.me?.role}</small></p>
			<hr />
			{#if session.may('admin')}<a class="item" href={rooted('/welcome')} onclick={close}>
					Welcome
				</a>{/if}
			<a
				class="item"
				href={rooted(
					`/login?password&to=${encodeURIComponent(pathIn(page.url.pathname) + page.url.search)}`
				)}
				onclick={close}
			>
				Change password
			</a>
			<button class="item" onclick={signOut}>Sign out</button>
			<p class="version">flo {session.version?.version}</p>
		{/snippet}
	</Pop>
</header>
<!-- Not in the header: a filter of its theme would hold them inside it. -->
{#if Help}<Help onclose={toggleHelp} />{/if}
<Tip />

<style>
	header {
		display: flex;
		align-items: center;
		gap: 4px;
		height: max(48px, calc(var(--touch) + 8px));
		padding-inline: var(--edge);
		position: relative;
		z-index: 30;
	}
	.brand {
		display: flex;
		align-items: center;
		gap: 7px;
		color: var(--ink);
		text-decoration: none;
		font-weight: 800;
		font-size: 23px;
		letter-spacing: -0.03em;
		margin-right: 20px;
	}
	.wide {
		display: flex;
		gap: 2px;
		flex: 1;
		min-width: 0;
	}
	header :global(.t-tab) {
		display: inline-flex;
		align-items: center;
		gap: 4px;
		padding: 6px 12px;
		border: 0;
		font-size: 14px;
		line-height: 20px;
		white-space: nowrap;
		letter-spacing: 0;
		font-weight: 500;
		text-transform: none;
	}
	header :global(.t-tab:is([aria-current], .t-current)) {
		font-weight: 600;
	}
	header :global(button.t-tab:not(.t-current)) {
		background: none;
		box-shadow: none;
	}
	header :global(.icon) {
		display: grid;
		place-items: center;
		width: max(36px, var(--touch));
		height: max(36px, var(--touch));
		padding: 0;
		border: 0;
		border-radius: var(--radius-small);
		background: none;
		color: var(--ink-secondary);
		position: relative;
	}
	header :global(.icon:hover) {
		color: var(--ink);
		background: var(--tint);
	}
	.bell b {
		position: absolute;
		top: 3px;
		right: 1px;
		min-width: 16px;
		height: 16px;
		padding: 0 4px;
		border-radius: 8px;
		background: var(--urgent-background);
		color: var(--urgent-ink);
		font-size: 10.5px;
		line-height: 16px;
		font-weight: 700;
		text-align: center;
	}
	.demo {
		padding: 2px 8px;
		border-radius: 4px;
		background: var(--fill-attention);
		color: var(--ink-attention);
		font-size: 12.5px;
		font-weight: 600;
		white-space: nowrap;
		text-decoration: none;
	}
	.group {
		margin: 6px 10px 2px;
		color: var(--ink-muted);
		font-size: 12px;
	}
	.me {
		display: grid;
		margin: 6px 10px;
	}
	.me small,
	.version {
		color: var(--ink-muted);
		font-size: 12px;
	}
	.version {
		margin: 6px 10px 4px;
	}
	.narrow {
		display: none;
		margin-left: -8px;
	}
	@media (max-width: 1080px) {
		.wide {
			display: none;
		}
		.narrow {
			display: block;
		}
		.brand {
			margin-right: auto;
		}
	}
	/* Rows for a finger are high. So the pages of a group stand side by side. */
	@media (max-width: 1080px) and (pointer: coarse) {
		.narrow nav {
			display: grid;
			grid-template-columns: repeat(2, auto);
		}
		.narrow nav > :not(.in) {
			grid-column: 1 / -1;
		}
	}
</style>
