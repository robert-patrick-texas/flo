/** How long the audit, the log of searches and the list of imports stay: one option of the server holds for all of them. */
import { api, type Schema } from '#lib/api/client.ts';
import { useGet } from '#lib/ask/ask.ts';
import { plural } from '#lib/format.ts';

const OPTION = 'retention.audit_days';

/** "730 days", as it is in force. undefined: the server has not said it, and nobody guesses. */
export function daysIn(options: readonly Pick<Schema['Option'], 'key' | 'value'>[] | undefined) {
	const days = Number(options?.find((o) => o.key === OPTION)?.value);
	return days > 0 ? plural(days, 'day') : undefined;
}

export function useKept(): { readonly time: string | undefined } {
	const options = useGet(
		() => ['options', OPTION],
		(signal) => api.GET('/options', { signal })
	);
	return {
		get time() {
			return daysIn(options.data?.items);
		}
	};
}
