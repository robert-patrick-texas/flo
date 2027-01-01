<script lang="ts">
	/** All help: each page of flo in the order of the menus, and a search in the texts. */
	import { byMenu, found, pathOf } from '#lib/help/all.ts';
	import { plain } from '#lib/help/texts.ts';
	import { rooted } from '#lib/root.ts';
	import { session } from '#lib/state/session.svelte.ts';

	let typed = $state('');
	const may = (role: Parameters<typeof session.may>[0]): boolean => session.may(role);
	const groups = $derived(
		byMenu(may)
			.map((g) => ({
				name: g.name,
				pages: g.pages.flatMap((help) => {
					const lines = found(help, typed, may);
					return lines ? [{ help, lines }] : [];
				})
			}))
			.filter((g) => g.pages.length > 0)
	);
	const total = $derived(groups.reduce((a, g) => a + g.pages.length, 0));
</script>

<svelte:head><title>All help · flo</title></svelte:head>
<main>
	<h1>All help</h1>
	<p class="lead">What each page shows. On any page, the key <kbd>?</kbd> opens its help.</p>
	<label>
		<span class="sr-only">Search the help</span>
		<input type="search" bind:value={typed} placeholder="A word, such as backup" maxlength="100" />
	</label>
	<p class="sr-only" role="status">
		{typed.trim() === '' ? '' : total === 1 ? '1 page found' : `${total} pages found`}
	</p>
	{#each groups as g (g.name)}
		<section aria-label={g.name}>
			<h2>{g.name}</h2>
			<ul>
				{#each g.pages as { help, lines } (help.routes[0])}
					<li>
						<a href={rooted(`/help${pathOf(help)}`)}>{help.title}</a>
						<p>{help.what}</p>
						{#each lines as s (s.title)}<p class="line"><b>{plain(s.title)}:</b> {s.line}</p>{/each}
					</li>
				{/each}
			</ul>
		</section>
	{:else}
		<p>No help has these words. Try fewer, or another one.</p>
	{/each}
</main>

<style>
	input {
		width: min(420px, 100%);
		height: max(36px, var(--touch));
		margin-top: 16px;
		padding: 0 12px;
		border: 1px solid var(--edge-control);
		border-radius: var(--corner);
		background: var(--surface);
		color: var(--ink);
	}
	section {
		max-width: 1100px;
	}
	h2 {
		margin: 24px 0 8px;
		font: 600 17px/24px var(--font-body);
		letter-spacing: 0;
	}
	ul {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(min(320px, 100%), 1fr));
		gap: 14px 28px;
		margin: 0;
		padding: 0;
		list-style: none;
	}
	a {
		display: inline-flex;
		align-items: center;
		min-height: var(--touch);
		font-weight: 600;
	}
	li p {
		margin: 0;
		color: var(--ink-secondary);
	}
	.line {
		margin-top: 4px;
		font-size: 13px;
	}
</style>
