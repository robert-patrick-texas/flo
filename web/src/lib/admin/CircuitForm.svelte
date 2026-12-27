<script lang="ts">
	/** Adds or changes a circuit: the line behind an interface, with its rate. */
	import { untrack } from 'svelte';
	import { api, type Schema } from '../api/client.ts';
	import { useGet } from '../ask/ask.ts';
	import Check from '../forms/Check.svelte';
	import Field from '../forms/Field.svelte';
	import Editor from './Editor.svelte';
	import { choices, idOf, useRouters } from './lists.ts';
	import Supplied from './Supplied.svelte';
	import { rateOf, rateText } from './words.ts';

	let { circuit, onclose }: { circuit?: Schema['Circuit'] | undefined; onclose: () => void } =
		$props();
	const old = untrack(() => circuit);
	const routers = useRouters();
	let name = $state(old?.name ?? '');
	let router = $state(old?.router?.id ?? '');
	let port = $state(old?.interface_id == null ? '' : String(old.interface_id));
	let rateIn = $state(old ? rateText(old.rate_in) : '');
	let rateOut = $state(old ? rateText(old.rate_out) : '');
	let carrier = $state(old?.carrier ?? '');
	let backup = $state(old?.backup ?? false);
	let internet = $state(old?.internet ?? false);
	let enabled = $state(old?.enabled ?? true);
	const ports = useGet(
		() => ['interfaces', 'choices', router],
		(signal) =>
			api.GET('/interfaces', {
				params: { query: { router: Number(router), limit: 1000 } },
				signal
			}),
		() => router !== ''
	);
	const rates = $derived({ in: rateOf(rateIn), out: rateOf(rateOut) });
	const bad = (text: string, rate: number | null): string | undefined =>
		text !== '' && !rate ? 'Give a number, or 100M, 1G or 10G.' : undefined;
	const RATE = 'In bits a second, such as 100M or 1G.';
</script>

<Editor
	title={old ? `Change ${old.name}` : 'Add a circuit'}
	said="{name} is saved."
	{onclose}
	stop={!rates.in || !rates.out}
	send={(dry_run) => {
		const body = {
			name: name.trim(),
			interface_id: idOf(port),
			rate_in: rates.in ?? 0,
			rate_out: rates.out ?? 0,
			...(carrier.trim() ? { carrier: carrier.trim() } : {}),
			backup,
			internet,
			enabled
		};
		return old
			? api.PUT('/circuits/{id}', {
					params: { path: { id: old.id }, query: { revision: old.revision, dry_run } },
					body
				})
			: api.POST('/circuits', { params: { query: { dry_run } }, body });
	}}
>
	{#snippet children(wrong)}
		<Supplied source={old?.source} />
		<Field label="Name" required maxlength={120} bind:value={name} error={wrong.of('name')} />
		<Field
			label="Router"
			bind:value={() => router, (v) => ((router = v), (port = ''))}
			options={choices(
				routers.data,
				(r) => r.name,
				'Not known yet',
				old?.router && { id: Number(old.router.id), name: old.router.name }
			)}
		/>
		{#if router !== ''}<Field
				label="Interface"
				bind:value={port}
				options={choices(
					ports.data,
					(i) => `${i.name} ${i.description}`,
					'Not known yet',
					old?.interface && router === old.router?.id
						? { id: Number(old.interface.id), name: old.interface.name }
						: undefined
				)}
				error={wrong.of('interface_id')}
			/>{/if}
		<Field
			label="Rate in, toward the site"
			required
			bind:value={rateIn}
			error={bad(rateIn, rates.in) ?? wrong.of('rate_in')}
			help={RATE}
		/>
		<Field
			label="Rate out"
			required
			bind:value={rateOut}
			error={bad(rateOut, rates.out) ?? wrong.of('rate_out')}
			help={RATE}
		/>
		<Field label="Carrier" maxlength={120} bind:value={carrier} error={wrong.of('carrier')} />
		<Check label="A backup line" bind:checked={backup} />
		<Check label="It leads to the Internet, not to the WAN" bind:checked={internet} />
		{#if old}<Check label="In use" bind:checked={enabled} />{/if}
	{/snippet}
</Editor>
