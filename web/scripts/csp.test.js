import { expect, test } from 'vitest';
import { firstFiles, inlineScripts, problems } from './csp.js';

test('finds inline scripts and leaves the others', () => {
	expect(inlineScripts('<script src="/a.js"></script><script>go()</script>')).toEqual(['go()']);
});

test('names what the content policy would refuse', () => {
	expect(problems('<div style="color:red">')).toEqual(['a style attribute']);
	expect(problems('<script src="https://example.com/a.js"></script>')).toEqual([
		'something from another server'
	]);
	expect(problems('<link rel="stylesheet" href="/a.css"><p>Plain</p>')).toEqual([]);
});

test('lists each file of the first page once', () => {
	const html =
		'<link rel="modulepreload" href="/_app/a.js"><link rel="icon" href="/i.svg"><script>import("/_app/a.js"); import("/_app/b.js")</script>';
	expect(firstFiles(html)).toEqual(['_app/a.js', '_app/b.js']);
});
