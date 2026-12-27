import { createQuery } from '@tanstack/svelte-query';
import { answer, api } from '../api/client.ts';

/**
 * What an address is. The headline and the card ask the same, so it is asked once. No old answer stays: the place of one address
 * beside the name of another would be wrong.
 */
export const useAddress = (address: () => string) =>
	createQuery(() => ({
		queryKey: ['address', address()],
		placeholderData: () => undefined,
		queryFn: ({ signal }: { signal: AbortSignal }) =>
			answer(
				api.GET('/explain/address/{address}', { params: { path: { address: address() } }, signal })
			)
	}));
