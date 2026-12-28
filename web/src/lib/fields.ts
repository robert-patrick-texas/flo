/** What came from outside, before anybody knows what it is. */
export type Fields = Record<string, unknown>;
export const isFields = (v: unknown): v is Fields =>
	typeof v === 'object' && v !== null && !Array.isArray(v);
