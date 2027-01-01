<script lang="ts">
	/** Adds or changes a VPN, a zero trust service or a partner: what comes out inside, and each tunnel outside. One request saves it all. */
	import { tick, untrack } from 'svelte';
	import { api, type Schema } from '../api/client.ts';
	import { useGet } from '../ask/ask.ts';
	import { allProviders } from '../define/all.ts';
	import Check from '../forms/Check.svelte';
	import Field from '../forms/Field.svelte';
	import {
		blank,
		countsAgain,
		KIND_HELP,
		KINDS,
		lineOf,
		MOST_TUNNELS,
		several,
		short,
		tunnelsOf,
		type Connection,
		type Kind
	} from './connections.ts';
	import Editor from './Editor.svelte';
	import { choices, idOf, siteName, useSites } from './lists.ts';
	import TunnelFields from './TunnelFields.svelte';

	let { connection, onclose }: { connection?: Connection | undefined; onclose: () => void } =
		$props();
	const old = untrack(() => connection);
	const sites = useSites();
	const providers = useGet(() => ['/providers'], allProviders);
	let name = $state(old?.name ?? '');
	let kind = $state<Kind>(old?.kind ?? 'vpn');
	let site = $state(old?.site_id == null ? '' : String(old.site_id));
	let ranges = $state((old?.ranges ?? []).map(short).join(' '));
	/** A partner has addresses of its own. For people of ours a site is the usual one: then every page knows them. */
	let by = $state<'site' | 'ranges'>(old && old.site_id == null ? 'ranges' : 'site');
	const bySite = $derived(kind !== 'partner' && by === 'site');
	let hides = $state(old?.hides ?? false);
	/** A VPN hides nobody as a rule. Where a file said so all the same, it stays until somebody changes it here. */
	const hidesAsked = $derived(kind !== 'vpn' || (old?.hides ?? false));
	let lines = $state(old ? old.tunnels.map(lineOf) : [blank()]);
	const known = new Map(untrack(() => lines).map((l, i) => [l.key, old?.tunnels[i]]));
	/** The tunnels of the last question, by their keys: a mistake stays with its tunnel when another one goes. */
	let sent = $state.raw<number[]>([]);
	let rows = $state<HTMLElement>();
	/** Only a site that lies behind a firewall can be the inside. */
	const behind = $derived({
		items: sites.data?.items.filter((s) => (s.behind_ids?.length ?? 0) > 0) ?? []
	});

	const body = (): Schema['ConnectionInput'] => ({
		name: name.trim(),
		kind,
		site_id: bySite ? idOf(site) : null,
		ranges: bySite ? [] : several(ranges),
		hides: hidesAsked && hides,
		tunnels: tunnelsOf(lines)
	});
	const again = $derived(countsAgain(old, body()));
	/** A tunnel that comes or goes changes the form as typing does: what the API said about the one before no longer holds. */
	const changed = (at: HTMLElement): boolean =>
		at.dispatchEvent(new Event('change', { bubbles: true }));
	async function focusRow(i: number): Promise<void> {
		await tick();
		rows?.querySelectorAll<HTMLElement>('fieldset')[i]?.querySelector('input')?.focus();
	}
	function add(at: HTMLElement): void {
		changed(at);
		// The first of two is the main one as a rule, and the form says so where a person can change it.
		lines.push(blank(lines.at(-1)));
		void focusRow(lines.length - 1);
	}
	function remove(i: number, at: HTMLElement): void {
		changed(at);
		lines.splice(i, 1);
		void focusRow(Math.max(0, i - 1));
	}
</script>

<Editor
	title={old ? `Change ${old.name}` : 'Add a connection'}
	said="{name} is saved."
	{onclose}
	send={(dry_run) => {
		sent = lines.map((l) => l.key);
		return old
			? api.PUT('/connections/{id}', {
					params: { path: { id: old.id }, query: { revision: old.revision, dry_run } },
					body: body()
				})
			: api.POST('/connections', { params: { query: { dry_run } }, body: body() });
	}}
>
	{#snippet children(wrong)}
		<Field label="Name" required maxlength={120} bind:value={name} error={wrong.of('name')} />
		<Field
			label="Kind"
			bind:value={() => kind, (v) => (kind = v as Kind)}
			options={KINDS}
			error={wrong.of('kind')}
			help={KIND_HELP[kind]}
		/>
		<div class="connection-inside">
			{#if kind !== 'partner'}<Field
					label="What comes out inside"
					bind:value={() => by, (v) => (by = v as typeof by)}
					options={[
						{ value: 'site', name: 'A site that lies behind the firewall' },
						{ value: 'ranges', name: 'Addresses' }
					]}
				/>{/if}
			{#if bySite}<Field
					label="Site"
					required
					bind:value={site}
					options={choices(
						behind,
						siteName,
						'Choose a site',
						old?.site && { id: old.site_id, name: old.site.name }
					)}
					error={wrong.of('site_id')}
					help="Not there? First say at the site by which firewall its people come in."
				/>
			{:else}<Field
					label={kind === 'partner' ? 'Addresses of the partner' : 'Addresses'}
					required
					bind:value={ranges}
					error={wrong.of('ranges') ?? wrong.of('site_id')}
					help={kind === 'partner'
						? 'As they come out of the tunnel: addresses or ranges, with a space between them.'
						: 'The pool, or the address of the connector. A space between several.'}
				/>{/if}
			{#if hidesAsked}<Check
					label="It hides addresses"
					bind:checked={hides}
					help="The {{ vpn: 'gateway', 'zero-trust': 'connector', partner: 'partner' }[
						kind
					]} translates, so many people stand behind one address."
				/>{/if}
		</div>
		<div class="tunnels" bind:this={rows}>
			{#each lines as l, i (l.key)}
				{const at = $derived(sent.indexOf(l.key))}
				<TunnelFields
					bind:line={() => l, (now) => (lines[i] = now)}
					n={i + 1}
					many={lines.length > 1}
					{kind}
					sites={sites.data}
					providers={providers.data}
					old={known.get(l.key)}
					of={(field) => (at < 0 ? undefined : wrong.of(`tunnels.${at}.${field}`))}
					onremove={lines.length > 1 ? (el) => remove(i, el) : undefined}
				/>
			{/each}
			{#if lines.length < MOST_TUNNELS}<div>
					<button type="button" class="quiet" onclick={(e) => add(e.currentTarget)}>
						Add a tunnel
					</button>
				</div>{/if}
		</div>
		{#if again}<p class="again">
				flo then counts again the days that still have flow records. No total of the enterprise
				changes.
			</p>{/if}
	{/snippet}
</Editor>

<style>
	:global(dialog:has(.connection-inside)) {
		width: min(560px, calc(100vw - 28px));
	}
	.connection-inside,
	.tunnels {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: 16px;
	}
	.again {
		margin: 0;
		padding: 9px 12px;
		border-radius: var(--corner);
		background: var(--surface-alt);
		font-size: 13px;
	}
</style>
