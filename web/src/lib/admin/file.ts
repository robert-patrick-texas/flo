/** Reads a chosen file as text for an import. */
export const MOST_BYTES = 32 * 1024 * 1024;

/** Text that is not UTF-8 is refused: a browser would put a question mark in the place of each letter it cannot read. */
export async function readText(file: Blob): Promise<{ text: string } | { wrong: string }> {
	if (file.size === 0) return { wrong: 'This file is empty.' };
	if (file.size > MOST_BYTES)
		return { wrong: 'This file is larger than 32 MB. Split it, then import each part.' };
	try {
		return { text: new TextDecoder('utf-8', { fatal: true }).decode(await file.arrayBuffer()) };
	} catch {
		return { wrong: 'This file is not UTF-8. Save it as "CSV UTF-8", then choose it again.' };
	}
}
