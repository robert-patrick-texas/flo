import { api } from '../api/client.ts';
import { useGet } from '../ask/ask.ts';

/** What an address is. The headline and the card ask the same, so it is asked once. */
export const useAddress = (address: () => string) =>
	useGet(
		() => ['address', address()],
		(signal) =>
			api.GET('/explain/address/{address}', { params: { path: { address: address() } }, signal })
	);
