/** The rules for the web pages: strict types, 300 lines a file, no raw HTML, no style attribute. */
import js from '@eslint/js';
import svelte from 'eslint-plugin-svelte';
import globals from 'globals';
import ts from 'typescript-eslint';

// The content policy refuses style="...". The directive style:width sets the same through the browser.
const noStyleAttribute = {
	create: (context) => ({
		SvelteAttribute(node) {
			if (node.key?.name === 'style')
				context.report({ node, message: 'No style attribute: use a class or style:.' });
		}
	})
};

export default ts.config(
	{
		ignores: [
			'build/',
			'.svelte-kit/',
			'node_modules/',
			'playwright-report/',
			'test-results/',
			'src/lib/api/schema.d.ts',
			'static/themes/'
		]
	},
	js.configs.recommended,
	...ts.configs.strict,
	...svelte.configs.recommended,
	...svelte.configs.prettier,
	{
		languageOptions: { globals: { ...globals.browser } },
		plugins: { flo: { rules: { 'no-style-attribute': noStyleAttribute } } },
		rules: {
			'max-lines': ['error', 300],
			'svelte/no-at-html-tags': 'error',
			'svelte/no-navigation-without-resolve': 'off', // flo is always at the root of its address
			'flo/no-style-attribute': 'error',
			'no-restricted-imports': [
				'error',
				{
					patterns: [
						{
							group: ['echarts', 'echarts/*'],
							message:
								'ECharts is only for src/lib/charts/graph: flo draws the other charts itself (P-03).'
						}
					]
				}
			]
		}
	},
	{
		files: ['**/*.svelte', '**/*.svelte.ts'],
		languageOptions: { parserOptions: { parser: ts.parser, extraFileExtensions: ['.svelte'] } }
	},
	// A test that finds nothing where it expects something should fail there.
	{ files: ['**/*.test.ts'], rules: { '@typescript-eslint/no-non-null-assertion': 'off' } },
	{ files: ['src/lib/charts/graph/**'], rules: { 'no-restricted-imports': 'off' } },
	{
		files: ['scripts/**', 'e2e/**', '*.config.*'],
		languageOptions: { globals: { ...globals.node } }
	}
);
