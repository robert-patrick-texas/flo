<script lang="ts">
	/** Opens a short link: it finds the stored view and goes to its page. */
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { answer, api, ApiProblem, type Schema } from '#lib/api/client.ts';
	import Said from '#lib/frame/Said.svelte';
	import { troubleOf } from '#lib/frame/states.ts';
	import Waiting from '#lib/frame/Waiting.svelte';
	import { inside } from '#lib/inside.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { notices } from '#lib/state/notices.svelte.ts';
	import type { Choice } from '#lib/state/terms.ts';

	let failed = $state.raw<Error | null>(null);
	const start = (): void => void show(page.params['code'] ?? '');
	$effect(start);

	/** The terms of the search text that some stored views have. */
	async function typed(text: string | undefined): Promise<Choice[]> {
		if (!text) return [];
		const parsed = await answer(api.POST('/search/parse', { body: { text } }));
		const wrong = parsed.mistakes[0];
		if (wrong)
			throw new ApiProblem({
				code: 'unknown_name',
				status: 422,
				title: wrong.message,
				next: 'Ask for a new link.'
			});
		return parsed.terms.map((term) => ({ term }));
	}
	async function show(code: string): Promise<void> {
		failed = null;
		try {
			const share = await answer(api.GET('/shares/{code}', { params: { path: { code } } }));
			const { total, ...others } = share.options ?? {};
			const options = Object.fromEntries(
				Object.entries(others).filter((o): o is [string, string] => typeof o[1] === 'string')
			);
			say(share);
			// Only a page of flo, whatever is stored.
			const to = inside(share.page, '/explore');
			const extra = await typed(share.focus.search);
			await goto(focus.hrefOf(to, share.focus, { extra, options, total: total === true }), {
				replace: true
			});
		} catch (e) {
			failed = e instanceof Error ? e : new Error('The link did not open.');
		}
	}
	function say(share: Schema['Share']): void {
		if (share.hidden) notices.say('Your role hides a part of this view.', { bad: true });
		const names = share.changed.map((c) => c.name);
		if (names.length > 0)
			notices.say(`${names.join(', ')} changed since this link was made. You see what holds now.`);
	}
</script>

<svelte:head><title>Shared view · flo</title></svelte:head>
<main>
	{#if failed}<Said trouble={troubleOf(failed)} height={320} again={start} />{:else}<Waiting />{/if}
</main>
