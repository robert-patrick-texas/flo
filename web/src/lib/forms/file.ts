/** Reads a chosen file as text for an import. The API counts the bytes that it gets, and not those of the file. */
export const MOST_BYTES = 32 * 1024 * 1024;
const LARGE = 'Split it, then import each part.';

/** Whether the text is too large as it is sent: in JSON a quote and the end of a line take two bytes. */
export const tooLarge = (text: string, most = MOST_BYTES): boolean =>
	new Blob([JSON.stringify(text)]).size > most;

/**
 * Text that is not UTF-8 is refused: a browser would put a question mark in the place of each letter it cannot read. The mark at the start
 * of a file stays: without it a spreadsheet reads the file wrong when a person saves it from flo again.
 */
export async function readText(file: Blob): Promise<{ text: string } | { wrong: string }> {
	if (file.size === 0) return { wrong: 'This file is empty.' };
	if (file.size > MOST_BYTES) return { wrong: `This file is larger than 32 MB. ${LARGE}` };
	try {
		const text = new TextDecoder('utf-8', { fatal: true, ignoreBOM: true }).decode(
			await file.arrayBuffer()
		);
		return tooLarge(text)
			? { wrong: `This file is larger than 32 MB as it is sent: each quote counts twice. ${LARGE}` }
			: { text };
	} catch {
		return { wrong: 'This file is not UTF-8. Save it as "CSV UTF-8", then choose it again.' };
	}
}
