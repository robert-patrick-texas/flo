<script lang="ts">
	/** The first page for an admin: what is set up, what is next, and the demo network. */
	import { useQueryClient } from '@tanstack/svelte-query';
	import { answer, api, type Schema } from '#lib/api/client.ts';
	import { useGet } from '#lib/ask/ask.ts';
	import { plural } from '#lib/format.ts';
	import { Wrong } from '#lib/forms/wrong.svelte.ts';
	import Icon from '#lib/frame/Icon.svelte';
	import Panel from '#lib/frame/Panel.svelte';
	import Said from '#lib/frame/Said.svelte';
	import { guideHref } from '#lib/help/texts.ts';
	import { rooted } from '#lib/root.ts';
	import { session } from '#lib/state/session.svelte.ts';

	type Step = Schema['WelcomeStep'];
	const WORDS: Record<Step['state'], string> = {
		done: 'Done',
		next: 'Next',
		later: 'Later',
		problem: 'Look at this'
	};
	const refused = {
		refused: true,
		title: 'Only admins can see this.',
		next: 'An admin can give you this role, under Admin, Users.'
	};
	const GUIDE = [
		{ page: 'start', name: 'First steps', about: 'From an empty server to the first chart' },
		{ page: 'explore', name: 'Explore', about: 'Find who uses the network, in four clicks' },
		{ page: 'quality', name: 'Can I trust the numbers?', about: 'Gaps, roles and coverage' },
		{ page: 'command-line', name: 'Command line', about: 'flo top, flo explain and flo tui' }
	];
	/** What the demo has to show (docs/guide/start.md has the whole list). */
	const DEMO = [
		{
			href: '/explore',
			name: 'Explore',
			about: 'Backups fill the night, one site after the other'
		},
		{ href: '/wall', name: 'Wall screen', about: 'Network today, for a large screen' },
		{ href: '/alerts', name: 'Alerts', about: 'A full circuit, and calls to a threat address' },
		{
			href: '/insight/security?view=patterns',
			name: 'Security',
			about: 'pc-s12-009 tries over 200 hosts in an hour. The column Answered shows a scan'
		}
	];

	const client = useQueryClient();
	const admin = $derived(session.may('admin'));
	const welcome = useGet(
		() => ['welcome'],
		(signal) => api.GET('/welcome', { signal })
	);
	const steps = $derived(welcome.data?.steps ?? []);
	const needed = $derived(steps.filter((s) => s.needed));
	const more = $derived(steps.filter((s) => !s.needed));
	const open = $derived(needed.filter((s) => s.state !== 'done'));
	const next = $derived(open.find((s) => s.state === 'problem') ?? open[0]);
	const demo = $derived(welcome.data?.demo === true);
	const explore = $derived({ page: '/explore', title: demo ? 'Explore the demo' : 'Explore' });
	const first = $derived(next && !demo ? next : welcome.data && explore);
	const headline = $derived(
		!welcome.data
			? 'Welcome to flo'
			: open.length === 0
				? 'flo is ready'
				: open.length === needed.length
					? 'Welcome to flo'
					: `${plural(open.length, 'step')} to go`
	);

	const wrong = new Wrong();
	async function show(enabled: boolean): Promise<void> {
		const done = await wrong.during(async () => {
			await answer(api.PUT('/demo', { body: { enabled } }));
			await client.invalidateQueries({ queryKey: ['welcome'] });
		});
		if (done) location.reload(); // everything on the page belongs to the other network
	}
</script>

<svelte:head><title>Welcome · flo</title></svelte:head>

{#snippet row(s: Step)}
	<li>
		<!-- While the demo is shown, that page has the demo, and what a person adds there goes with it. -->
		<a class={['step', s.state]} href={welcome.data?.demo ? undefined : rooted(s.page)}>
			<span class="mark" aria-hidden="true">
				{#if s.state === 'done'}<Icon
						name="check"
						size={16}
					/>{:else if s.state === 'problem'}!{/if}
			</span>
			<span class="text"><b>{s.title}</b><small>{s.detail}</small></span>
			<span class="state">{WORDS[s.state]}</span>
		</a>
	</li>
{/snippet}

<main>
	{#if !admin}
		<Said trouble={refused} height={320} />
	{:else}
		<div class="hero">
			<div>
				<h1>{headline}</h1>
				<p class="lead">
					{#if welcome.data?.demo}
						The pages show the demo network. This list is about your own network, and flo stores its
						flows all the time. To do a step, press Show my own network.
					{:else if next}
						{next.detail}
					{:else}
						Flows arrive, and flo knows where they belong. The steps on the right make it say more.
					{/if}
				</p>
			</div>
			{#if first}<a class="t-primary go" href={rooted(first.page)}>
					{first.title}<Icon name="right" size={16} />
				</a>{/if}
		</div>
		<div class="grid">
			<Panel title="What flo needs" span={7} ask={welcome} height={330}>
				<ol class="steps">
					{#each needed as s (s.key)}{@render row(s)}{/each}
				</ol>
			</Panel>
			<Panel title="What makes it better" span={5} ask={welcome} height={330}>
				<ul class="steps">
					{#each more as s (s.key)}{@render row(s)}{/each}
				</ul>
			</Panel>
			<section class="t-panel demo" aria-labelledby="demo-title">
				<h2 id="demo-title">Demo network</h2>
				{#if welcome.data?.demo}
					<p>Everybody sees the demo network now, and the header says so. Look at these first:</p>
					<ul class="links">
						{#each DEMO as d (d.href)}
							<li><a href={rooted(d.href)}>{d.name}</a><small>{d.about}</small></li>
						{/each}
					</ul>
					<button class="control" disabled={wrong.busy} onclick={() => show(false)}>
						Show my own network
					</button>
				{:else}
					<p>
						A made-up company with 40 sites and ten days of traffic. Everybody who uses flo sees it
						until you turn it off. flo stores your own flows all the time.
					</p>
					<p>First make it on the server, once: <code>sudo flo demo</code></p>
					<button class="control" disabled={wrong.busy} onclick={() => show(true)}>
						Show the demo
					</button>
				{/if}
				{#if wrong.rest}<p class="error" role="alert">{wrong.rest}</p>{/if}
			</section>
			<section class="t-panel guide" aria-labelledby="guide-title">
				<h2 id="guide-title">Guide</h2>
				<ul class="links">
					{#each GUIDE as g (g.page)}
						<li>
							<a href={guideHref(g.page)} target="_blank" rel="noreferrer">{g.name}</a>
							<small>{g.about}</small>
						</li>
					{/each}
				</ul>
			</section>
		</div>
	{/if}
</main>

<style>
	.go {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		height: max(40px, var(--touch));
		padding: 0 14px 0 18px;
		border-radius: var(--corner);
		font-weight: 600;
		text-decoration: none;
	}
	.steps,
	.links {
		list-style: none;
		margin: 0;
		padding: 0;
	}
	.step {
		display: grid;
		grid-template-columns: 26px minmax(0, 1fr) auto;
		gap: 12px;
		align-items: center;
		min-height: max(58px, var(--touch));
		padding: 8px 10px;
		border-radius: var(--corner);
		color: var(--ink);
		text-decoration: none;
	}
	.step[href]:hover {
		background: var(--tint);
	}
	.mark {
		display: grid;
		place-items: center;
		width: 26px;
		height: 26px;
		border: 1.7px solid var(--edge-control);
		border-radius: 50%;
		color: var(--ink-secondary);
		font-weight: 700;
	}
	.next .mark {
		border: 7px solid var(--flow-in);
	}
	.done .mark {
		border-color: transparent;
		background: var(--tint);
	}
	.problem .mark {
		border-color: var(--edge-error);
		color: var(--ink-error);
	}
	.text b {
		display: block;
		font-weight: 600;
	}
	small {
		display: block;
		color: var(--ink-secondary);
		font-size: 13px;
		line-height: 18px;
	}
	.state {
		color: var(--ink-secondary);
		font-size: 12.5px;
	}
	.next .state {
		color: var(--ink);
		font-weight: 600;
	}
	.problem .state {
		color: var(--ink-error);
		font-weight: 600;
	}
	.demo,
	.guide {
		padding: 12px 16px 16px;
	}
	.demo {
		grid-column: span 7;
	}
	.guide {
		grid-column: span 5;
	}
	h2 {
		margin: 0;
		font-size: 15px;
		line-height: 20px;
		font-weight: 600;
	}
	.demo p {
		max-width: 62ch;
		margin: 6px 0 12px;
		color: var(--ink-secondary);
	}
	.demo .links {
		margin-bottom: 16px;
	}
	.demo button {
		height: max(36px, var(--touch));
		padding: 0 16px;
		border-radius: var(--corner);
		font-weight: 600;
	}
	.demo .error {
		margin: 12px 0 0;
		color: var(--ink-error);
	}
	.links {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(190px, 1fr));
		gap: 10px 16px;
		margin-top: 10px;
	}
	@media (max-width: 1080px) {
		.demo,
		.guide {
			grid-column: 1 / -1;
		}
		.hero {
			grid-template-columns: minmax(0, 1fr);
		}
		.go {
			justify-self: start;
		}
	}
</style>
