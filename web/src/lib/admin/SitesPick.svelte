<script lang="ts">
	/**
	 * Several sites in a form for an admin, in the order in which people chose them.
	 *
	 *     <SitesPick label="At the firewall of" bind:ids={behind} field="behind_ids" none="None" help="..." error={wrong.of('behind_ids')} />
	 */
	import type { Schema } from '../api/client.ts';
	import Choose from '../define/Choose.svelte';
	import { MOST_SITES, useSites } from './lists.ts';

	interface Props {
		label: string;
		ids: number[];
		/** Those that are chosen now, by name: the list has only the sites in use. */
		now?: readonly Schema['Ref'][] | undefined;
		/** The field of the API that they are for. It has room for some sites. */
		field: keyof typeof MOST_SITES;
		/** What it means that nothing is chosen. */
		none: string;
		/** Why a site is no choice, or undefined. */
		not?: (site: Schema['Site']) => string | undefined;
		help?: string;
		error?: string | undefined;
	}
	let { label, ids = $bindable(), now, field, none, not, help, error }: Props = $props();
	const sites = useSites();
	const most = $derived(MOST_SITES[field]);
	let box: HTMLDivElement;
	/** The data centers first: a firewall and a server network stand there as a rule. */
	const last = (s: Schema['Site']): number => (s.kind === 'field' ? 1 : 0);
	const options = $derived(
		sites.data?.items
			.toSorted((a, b) => last(a) - last(b))
			.map((s) => {
				const why = ids.includes(s.id)
					? undefined
					: (not?.(s) ?? (ids.length >= most ? `${most} at most` : undefined));
				return {
					id: s.id,
					name: s.code,
					detail: s.name,
					...(why === undefined ? {} : { not: why })
				};
			})
	);
	const nameOf = (id: number): string =>
		sites.data?.items.find((s) => s.id === id)?.code ??
		now?.find((r) => r.id === String(id))?.name ??
		`site number ${id}`;
	/** A button is no field, so the form around it hears of the change here. */
	function set(chosen: number[]): void {
		ids = chosen;
		box.dispatchEvent(new Event('change', { bubbles: true }));
	}
</script>

<div bind:this={box}>
	<Choose
		{label}
		{none}
		sections={[{ name: 'Sites', options, chosen: ids, set, of: nameOf }]}
		{error}
	/>
	{#if help}<p>{help}</p>{/if}
</div>

<style>
	div {
		display: grid;
		gap: 5px;
	}
	p {
		margin: 0;
		color: var(--ink-secondary);
		font-size: 12.5px;
		line-height: 18px;
	}
</style>
