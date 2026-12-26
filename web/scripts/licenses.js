/** Checks the license of each package in package-lock.json against licenses.json. */
import { readFileSync } from 'node:fs';

const read = (name) => JSON.parse(readFileSync(new URL(`../${name}`, import.meta.url), 'utf8'));

/** "(MIT OR GPL-2.0)" is fine when one side is. "MIT AND ISC" needs both. */
export function allowed(license, list) {
	const plain = String(license ?? '').replace(/^\((.*)\)$/, '$1');
	return plain.split(' OR ').some((side) => side.split(' AND ').every((id) => list.includes(id)));
}

function main() {
	const { shipped, tools, build_only } = read('licenses.json');
	const bad = Object.entries(read('package-lock.json').packages)
		.filter(
			([path, p]) =>
				path !== '' &&
				!allowed(
					p.license,
					p.dev || build_only.some((name) => path.includes(`/${name}`))
						? [...shipped, ...tools]
						: shipped
				)
		)
		.map(([path, p]) => `${path.replace('node_modules/', '')}: ${p.license ?? 'no license'}`);
	if (bad.length > 0) {
		console.error(
			`These packages have a license that licenses.json does not allow:\n${bad.join('\n')}`
		);
		process.exit(1);
	}
}

if (import.meta.url === `file://${process.argv[1]}`) main();
