<script lang="ts">
	/** Where messages go: a webhook and syslog. Both are off until an admin turns them on. */
	import { answer, api, type Schema } from '../api/client.ts';
	import { useGet } from '../ask/ask.ts';
	import Buttons from '../forms/Buttons.svelte';
	import Check from '../forms/Check.svelte';
	import Field from '../forms/Field.svelte';
	import { Wrong } from '../forms/wrong.svelte.ts';
	import Panel from '../frame/Panel.svelte';
	import { notices } from '../state/notices.svelte.ts';
	import { number } from './rules.ts';

	type Ways = Schema['AlertChannels'];
	const stored = useGet(
		() => ['alerts', 'ways'],
		(signal) => api.GET('/alert-channels', { signal })
	);
	const wrong = new Wrong();
	const test = new Wrong();

	interface Form {
		webhook: boolean;
		url: string;
		secret: string;
		syslog: boolean;
		address: string;
		hour: string;
	}
	const formOf = (w: Ways): Form => ({
		webhook: w.webhook_enabled,
		url: '',
		secret: '',
		syslog: w.syslog_enabled,
		address: w.syslog_address ?? '',
		hour: String(w.per_hour)
	});
	/** What the person typed. null: nothing yet, so the form shows what is stored. */
	let typed = $state<Form | null>(null);
	const same = (w: Ways): boolean =>
		typed === null || JSON.stringify(typed) === JSON.stringify(formOf(w));

	async function save(w: Ways, f: Form): Promise<void> {
		const saved = await wrong.during(async () => {
			await answer(
				api.PUT('/alert-channels', {
					params: { query: { revision: w.revision ?? 0 } },
					body: {
						webhook_enabled: f.webhook,
						syslog_enabled: f.syslog,
						per_hour: number(f.hour) || 0, // 0 is refused, and the API says why
						revision: w.revision ?? 0,
						...(f.url.trim() ? { webhook_url: f.url.trim() } : {}),
						...(f.secret ? { webhook_secret: f.secret } : {}),
						...(f.address.trim() ? { syslog_address: f.address.trim() } : {})
					}
				})
			);
		});
		if (!saved) return;
		await stored.refetch();
		typed = null;
		notices.say('It is saved. New alerts go there from now on.');
	}
	async function send(): Promise<void> {
		if (await test.during(async () => void (await answer(api.POST('/alert-channels/test')))))
			notices.say('The test message left flo. Look whether it is there.');
	}
</script>

<Panel title="Messages" ask={stored}>
	{#snippet children(w)}
		{const f = $derived(typed ?? formOf(w))}
		{const set = (change: Partial<Form>) => (typed = { ...f, ...change })}
		<p class="lead">
			A message says that an alert opened or closed. About a watched or threat range it says only
			that there is an alert, and never which one.
		</p>
		{#if w.last_error}
			<p class="error" role="status">
				<span aria-hidden="true">▲</span> The last message did not arrive: {w.last_error}.
			</p>
		{/if}
		<form onsubmit={(e) => (e.preventDefault(), void save(w, f))} novalidate>
			<fieldset>
				<legend>Webhook</legend>
				<Check
					label="Send to a webhook"
					bind:checked={() => f.webhook, (webhook) => set({ webhook })}
				/>
				<Field
					label="Address"
					type="url"
					autocomplete="off"
					required={f.webhook && !w.webhook_host}
					placeholder={w.webhook_host
						? `Stored, at ${w.webhook_host}`
						: 'https://chat.example.com/hook'}
					bind:value={() => f.url, (url) => set({ url })}
					error={wrong.of('webhook_url')}
					help={w.webhook_host
						? 'It is never shown again. Leave it empty to keep it'
						: 'Such as an incoming webhook of your chat'}
				/>
				<Field
					label="Key"
					type="password"
					autocomplete="new-password"
					placeholder={w.has_webhook_secret ? 'Stored' : ''}
					bind:value={() => f.secret, (secret) => set({ secret })}
					error={wrong.of('webhook_secret')}
					help="flo signs each message with it: HMAC-SHA256, in the header X-Flo-Signature"
				/>
			</fieldset>
			<fieldset>
				<legend>Syslog</legend>
				<Check label="Send to syslog" bind:checked={() => f.syslog, (syslog) => set({ syslog })} />
				<Field
					label="Address"
					required={f.syslog}
					placeholder="udp://syslog.example.com:514"
					bind:value={() => f.address, (address) => set({ address })}
					error={wrong.of('syslog_address')}
					help="udp:// or tcp://, with a port"
				/>
				<Field
					label="Messages an hour, at most"
					required
					inputmode="numeric"
					bind:value={() => f.hour, (hour) => set({ hour })}
					error={wrong.of('per_hour')}
					help="By each way. What does not fit in an hour is not sent"
				/>
			</fieldset>
			<div class="foot">
				<Buttons main="Save" {wrong} disabled={same(w)}>
					<button
						type="button"
						class="control"
						aria-disabled={test.busy || !same(w) || !(w.webhook_enabled || w.syslog_enabled)}
						onclick={() => {
							if (same(w) && (w.webhook_enabled || w.syslog_enabled)) void send();
						}}
					>
						{test.busy ? 'Sending' : 'Send a test'}
					</button>
				</Buttons>
				{#if test.rest}<p class="error" role="alert">
						<span aria-hidden="true">▲</span>
						{test.rest}
					</p>{/if}
			</div>
		</form>
	{/snippet}
</Panel>

<style>
	form {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(280px, 1fr));
		gap: 20px 40px;
		max-width: 1000px;
		margin-top: 14px;
	}
	fieldset {
		display: grid;
		align-content: start;
		gap: 14px;
		min-width: 0;
		margin: 0;
		padding: 0;
		border: 0;
	}
	legend {
		margin-bottom: 8px;
		font-weight: 600;
	}
	.foot {
		display: grid;
		grid-column: 1 / -1;
		gap: 10px;
	}
	.lead {
		margin: 0;
	}
	.error {
		margin: 10px 0 0;
		color: var(--ink-error);
	}
</style>
