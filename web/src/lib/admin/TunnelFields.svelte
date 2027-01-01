<script lang="ts">
	/** One tunnel in the form of a connection. It shows the fields that the kind needs, and one that has something in it already. */
	import type { Schema } from '../api/client.ts';
	import Field from '../forms/Field.svelte';
	import { OTHER_HELP, USES, type Kind, type Line } from './connections.ts';
	import { choices, siteName, type List } from './lists.ts';

	interface Props {
		line: Line;
		n: number;
		/** It stands beside others: then each one has a use. */
		many: boolean;
		kind: Kind;
		sites: List<Schema['Site']> | undefined;
		providers: { items: readonly Schema['Provider'][] } | undefined;
		/** What was stored, for a site or a list that is in no choice any more. */
		old: Schema['Tunnel'] | undefined;
		of: (field: string) => string | undefined;
		onremove?: ((at: HTMLElement) => void) | undefined;
	}
	let { line = $bindable(), n, many, kind, sites, providers, old, of, onremove }: Props = $props();
	const named = $derived(line.other.trim() !== '' || line.provider !== '');
	const other = $derived(kind !== 'vpn' || named);
	/** The port tells a tunnel apart only where anybody can be at the other end. */
	const ports = $derived(!named || line.ports.trim() !== '');
</script>

<fieldset>
	<legend>{many ? `Tunnel ${n}` : 'Tunnel'}</legend>
	{#if onremove}<button
			type="button"
			class="quiet remove"
			onclick={(e) => onremove(e.currentTarget)}
		>
			Remove<span class="sr-only"> tunnel {n}</span>
		</button>{/if}
	<Field
		label="Outside, here"
		required
		bind:value={line.outside}
		error={of('outside')}
		help={kind === 'zero-trust'
			? 'The address of your connector, as the Internet sees it. A space between several.'
			: 'The address of your gateway, as the Internet sees it. A space between several.'}
	/>
	{#if other}
		<Field
			label="Outside, other end"
			bind:value={line.other}
			error={of('other_end')}
			help={OTHER_HELP[kind]}
		/>
	{:else}<p class="anybody">The other end is anybody: each person comes from any address.</p>{/if}
	{#if kind === 'zero-trust' || line.provider !== ''}
		<Field
			label="Or a provider list"
			bind:value={line.provider}
			options={choices(
				providers,
				(p) => p.name,
				'None',
				old?.provider && { id: old.provider_id, name: old.provider.name }
			)}
			error={of('provider_id')}
		/>
	{/if}
	<div class="two">
		<Field
			label="Ends at"
			bind:value={line.ends}
			options={choices(
				sites,
				siteName,
				'Not said',
				old?.ends_at && { id: old.ends_at_id, name: old.ends_at.name }
			)}
			error={of('ends_at_id')}
			help="The site of the gateway, such as DC1."
		/>
		{#if many}<Field
				label="Use"
				bind:value={() => line.use, (v) => (line.use = v as Line['use'])}
				options={USES}
				error={of('use')}
			/>{/if}
	</div>
	{#if ports}<Field
			label="More ports of the gateway"
			placeholder="udp/10000"
			bind:value={line.ports}
			error={of('ports')}
			help="flo knows ESP, UDP 500, 4500, 4501 and 443, and TCP 443."
		/>{/if}
</fieldset>

<style>
	fieldset {
		position: relative;
		display: grid;
		gap: 12px;
		min-width: 0;
		margin: 0;
		padding: 12px;
		border: 1px solid var(--border);
		border-radius: var(--corner);
	}
	legend {
		padding: 0 6px;
		font-size: 13px;
		font-weight: 600;
	}
	.remove {
		position: absolute;
		top: -4px;
		right: 8px;
	}
	.two {
		display: grid;
		grid-template-columns: 1fr 1fr;
		align-items: start;
		gap: 12px;
	}
	.anybody {
		margin: 0;
		color: var(--ink-secondary);
		font-size: 13px;
	}
	@media (max-width: 760px) {
		.two {
			grid-template-columns: minmax(0, 1fr);
		}
	}
</style>
