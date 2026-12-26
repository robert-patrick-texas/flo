/**
 * Runs after the build. It writes build/csp.json, from which flo-api makes its content policy: the hashes
 * of the inline scripts in index.html. It stops a build that the policy would break, or whose first page
 * grew too large.
 *
 *     { "script_hashes": ["sha256-..."], "script_bytes": 61234, "style_bytes": 20123 }
 */
import { createHash } from 'node:crypto';
import { readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { gzipSync } from 'node:zlib';

const LIMIT = { js: 130 * 1024, css: 28 * 1024 }; // gzip, for the first page

export function inlineScripts(html) {
	const all = [...html.matchAll(/<script(\s[^>]*)?>([\s\S]*?)<\/script>/gi)];
	return all.filter((m) => !/\ssrc\s*=/i.test(m[1] ?? '')).map((m) => m[2] ?? '');
}

export function problems(html) {
	const found = [];
	if (/<style[\s>]/i.test(html)) found.push('a <style> element');
	if (/\sstyle\s*=/i.test(html)) found.push('a style attribute');
	if (/<[a-z][^>]*\son[a-z]+\s*=/i.test(html)) found.push('an event handler in the HTML');
	if (/(?:src|href)="(?:https?:)?\/\//i.test(html)) found.push('something from another server');
	return found;
}

/** The files that index.html loads before the page runs. */
export function firstFiles(html) {
	const links = [...html.matchAll(/<link[^>]+href="\/([^"]+)"[^>]*>/gi)].filter((m) =>
		/rel="(?:modulepreload|stylesheet)"/i.test(m[0])
	);
	const scripts = [
		...html.matchAll(/<script[^>]+src="\/([^"]+)"/gi),
		...html.matchAll(/import\("\/([^"]+)"\)/g)
	];
	return [...new Set([...links, ...scripts].map((m) => m[1]))];
}

function main(root) {
	const html = readFileSync(join(root, 'index.html'), 'utf8');
	const found = problems(html);
	const size = { js: 0, css: 0 };
	for (const file of firstFiles(html))
		size[file.endsWith('.css') ? 'css' : 'js'] += gzipSync(readFileSync(join(root, file))).length;
	for (const kind of ['js', 'css'])
		if (size[kind] > LIMIT[kind])
			found.push(`${size[kind]} bytes of ${kind}, more than ${LIMIT[kind]}`);
	if (found.length > 0) {
		console.error(`web/build/index.html has ${found.join(', and ')}`);
		process.exit(1);
	}
	const hashes = inlineScripts(html).map(
		(s) => 'sha256-' + createHash('sha256').update(s).digest('base64')
	);
	writeFileSync(
		join(root, 'csp.json'),
		JSON.stringify(
			{ script_hashes: hashes, script_bytes: size.js, style_bytes: size.css },
			null,
			'\t'
		) + '\n'
	);
	console.log(
		`The first page loads ${(size.js / 1024).toFixed(1)} KB of script and ${(size.css / 1024).toFixed(1)} KB of style (gzip).`
	);
}

if (import.meta.url === `file://${process.argv[1]}`) main(process.argv[2] ?? 'build');
