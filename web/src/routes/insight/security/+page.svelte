<script lang="ts">
	/**
	 * Security: who had to do with a watched or threat range and whether the firewall stopped it, the list of those ranges, and
	 * what looks unusual. The first two are for operators and admins. A read-only account sees the third, and no word of the others.
	 */
	import { api } from '#lib/api/client.ts';
	import { useGet } from '#lib/ask/ask.ts';
	import { scopeOf } from '#lib/explore/subject.ts';
	import Partial from '#lib/frame/Partial.svelte';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import { period } from '#lib/time.ts';
	import Contacts from './Contacts.svelte';
	import Patterns from './Patterns.svelte';
	import Ranges from './Ranges.svelte';
	import { headline, patterns } from './security.ts';

	const VIEWS = [
		{ id: 'contacts', name: 'Contacts', role: 'operator' },
		{ id: 'ranges', name: 'Watched ranges', role: 'operator' },
		{ id: 'patterns', name: 'Unusual traffic', role: 'read-only' }
	] as const;
	const views = $derived(VIEWS.filter((v) => session.may(v.role)));
	const view = $derived((views.find((v) => v.id === focus.option('view')) ?? views[0])?.id);
	const body = $derived(focus.ask());
	const key = $derived(JSON.stringify(body));
	const contacts = useGet(
		() => ['security', 'contacts', key],
		(signal) => api.POST('/security/contacts', { body, signal }),
		() => view === 'contacts'
	);
	const hosts = useGet(
		() => ['security', 'hosts', key],
		(signal) => api.POST('/security/fan-out', { body, signal }),
		() => view === 'patterns'
	);
	const bytes = useGet(
		() => ['security', 'bytes', key],
		(signal) => api.POST('/security/fan-out', { body: { ...body, order: 'bytes' }, signal }),
		() => view === 'patterns'
	);
	const now = $derived(view === 'contacts' ? contacts : view === 'patterns' ? hosts : undefined);
	const title = $derived(
		view === 'contacts' && contacts.data
			? headline(contacts.data)
			: view === 'patterns' && hosts.data && (bytes.data || bytes.error)
				? patterns(hosts.data, bytes.data)
				: view === 'ranges'
					? 'Watched and threat ranges'
					: 'Security'
	);
	const LEAD = {
		contacts:
			'flo sees the traffic on both sides of the firewall. What only one side saw was stopped there.',
		ranges:
			'A threat should be blocked, and flo checks that it is. A watched range is allowed, and of interest. The audit keeps each look at this list.',
		patterns:
			'What a host does now, against what it usually does. A port or a network that is new is no fault by itself.'
	};
</script>

<svelte:head><title>Security · flo</title></svelte:head>
<main>
	<div class="hero">
		<div>
			<h1>
				{#if view !== 'ranges' && focus.terms.length > 0}<span class="of">
						{scopeOf(focus.terms)}:
					</span>{/if}
				{title}
			</h1>
			{#if view}<p class="lead">
					{LEAD[view]}
					{#if view === 'ranges' && focus.terms.length > 0}The selection does not narrow it.{/if}
					{#if now?.data}
						{period(Date.parse(now.data.info.from), Date.parse(now.data.info.to))}.
						<button
							class="quiet"
							aria-disabled={now.isFetching}
							onclick={() => now.isFetching || void now.refetch()}
						>
							Look again
						</button>
					{/if}
				</p>{/if}
		</div>
		{#if views.length > 1}
			<div class="seg" role="group" aria-label="What to show">
				{#each views as v, i (v.id)}
					<button
						aria-pressed={view === v.id}
						onclick={() => focus.setOption('view', i === 0 ? null : v.id)}
					>
						{v.name}
					</button>
				{/each}
			</div>
		{/if}
	</div>
	<Partial info={now?.data?.info} />
	{#if view === 'contacts'}
		{#if contacts.data?.ranges === 0}
			<p>
				flo looks for no address yet. Add the first range under
				<button class="quiet" onclick={() => focus.setOption('view', 'ranges')}>
					Watched ranges
				</button>.
			</p>
		{/if}
		<Contacts ask={contacts} pin={{ source: 'listContacts', ask: () => ({ ...body }) }} />
	{:else if view === 'ranges'}<Ranges />
	{:else}<Patterns {body} {hosts} {bytes} />{/if}
</main>
