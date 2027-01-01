<script lang="ts">
	/** The numbers by which flo judges new routers and tunnels. A change works at once, and counts nothing again. */
	import { useQueryClient } from '@tanstack/svelte-query';
	import { answer, api, type Schema } from '#lib/api/client.ts';
	import { useGet } from '#lib/ask/ask.ts';
	import Buttons from '#lib/forms/Buttons.svelte';
	import Field from '#lib/forms/Field.svelte';
	import { Wrong } from '#lib/forms/wrong.svelte.ts';
	import Panel from '#lib/frame/Panel.svelte';
	import { notices } from '#lib/state/notices.svelte.ts';

	type Limit = Schema['CheckLimit'];
	const UNITS: Record<Limit['unit'], string> = { days: 'days', percent: '%', bytes: 'bytes' };
	const client = useQueryClient();
	const wrong = new Wrong();
	const limits = useGet(
		() => ['check-limits'],
		(signal) => api.GET('/check-limits', { signal })
	);
	/** Only what a person typed. All else shows what is stored. */
	let typed = $state<Record<string, string>>({});
	/** The one that the typing began with. */
	let revision = 0;
	const value = (l: Limit): string => typed[l.key] ?? String(l.value);
	const changed = $derived(
		(limits.data?.items ?? []).filter((l) => value(l).trim() !== String(l.value))
	);
	function type(l: Limit, text: string): void {
		if (Object.keys(typed).length === 0) revision = limits.data?.revision ?? 0;
		typed[l.key] = text;
	}
	/** "New routers: days" says its unit already. */
	const label = (l: Limit): string => (l.unit === 'days' ? l.name : `${l.name}, ${UNITS[l.unit]}`);
	const help = (l: Limit): string =>
		`From ${l.low} to ${l.high}. ${l.value === l.shipped ? 'As flo came with it.' : `flo came with ${l.shipped}.`}`;

	async function save(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		if (changed.length === 0) return;
		// The number that flo came with is stored as none: a later version can bring a better one.
		const items = changed.map((l) => ({
			key: l.key,
			value: Number(value(l)) === l.shipped ? null : Number(value(l))
		}));
		const done = await wrong.during(async () => {
			await answer(api.PUT('/check-limits', { params: { query: { revision } }, body: { items } }));
			await client.invalidateQueries();
		});
		if (!done) return;
		typed = {};
		notices.say('The limits are saved. flo judges by them now.');
	}
</script>

<Panel title="Limits of checks" ask={limits}>
	{#snippet children(list)}
		<form onsubmit={save}>
			<p>They are estimates, and your network can need others. A change counts nothing again.</p>
			{#each list.items as l (l.key)}
				<div class="row">
					<Field
						label={label(l)}
						type="number"
						required
						min={l.low}
						max={l.high}
						step={1}
						bind:value={() => value(l), (v) => type(l, String(v ?? ''))}
						error={wrong.of(l.key)}
						help={help(l)}
					/>
					{#if value(l) !== String(l.shipped)}<button
							type="button"
							class="quiet"
							onclick={() => type(l, String(l.shipped))}
						>
							Set back<span class="sr-only">: {l.name}</span>
						</button>{/if}
				</div>
			{/each}
			<Buttons
				main="Save"
				{wrong}
				disabled={changed.length === 0}
				{...changed.length > 0 ? { oncancel: () => (typed = {}) } : {}}
			/>
		</form>
	{/snippet}
</Panel>

<style>
	form {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(min(100%, 340px), 1fr));
		gap: 16px 28px;
	}
	form > :global(:not(.row)) {
		grid-column: 1 / -1;
	}
	p {
		margin: 0;
		color: var(--ink-secondary);
	}
	.row {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto;
		align-items: start;
		gap: 8px;
	}
	.row button {
		margin-top: 24px;
	}
</style>
