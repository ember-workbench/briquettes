import emberRecommended from 'eslint-plugin-ember/configs/recommended';
import tseslint from 'typescript-eslint';

export default [
  {
    ignores: [
      'dist/**',
      'dist-ssr/**',
      'tmp/**',
      'test-results/**',
      'app/api/generated/**',
      'app/api/schema.ts',
    ],
  },
  {
    files: ['**/*.{js,mjs,cjs,ts,mts,gts}'],
    languageOptions: { parser: tseslint.parser },
    plugins: { '@typescript-eslint': tseslint.plugin },
    rules: {
      curly: ['error', 'all'],
      eqeqeq: 'error',
      'no-async-promise-executor': 'error',
      'no-constant-binary-expression': 'error',
      'no-debugger': 'error',
      'no-fallthrough': 'error',
      'no-unreachable': 'error',
      'no-unsafe-finally': 'error',
      'no-unsafe-optional-chaining': 'error',
      '@typescript-eslint/no-explicit-any': 'error',
      '@typescript-eslint/no-unused-vars': [
        'error',
        {
          ignoreRestSiblings: true,
          args: 'all',
          argsIgnorePattern: '^_',
          caughtErrorsIgnorePattern: '^_',
        },
      ],
    },
  },
  ...emberRecommended,
  {
    files: ['app/components/composer.gts', 'app/components/transcript.gts'],
    rules: {
      // The modifiers update focus after render and cancel pending work when removed.
      'ember/no-runloop': ['error', { allowList: ['schedule', 'cancel'] }],
    },
  },
  {
    files: ['app/conversation-session.ts', 'app/services/reads.ts'],
    rules: {
      // Coalesce updates in the actions queue outside the current render.
      'ember/no-runloop': ['error', { allowList: ['scheduleOnce', 'cancel'] }],
    },
  },
  {
    files: ['**/*.gts'],
    rules: {
      'ember/template-link-href-attributes': 'error',
      'ember/template-no-duplicate-id': 'error',
      'ember/template-no-empty-headings': 'error',
      'ember/template-no-heading-inside-button': 'error',
      'ember/template-no-invalid-aria-attributes': 'error',
      'ember/template-no-invalid-role': 'error',
      'ember/template-no-nested-interactive': 'error',
      'ember/template-no-triple-curlies': 'error',
      'ember/template-require-input-label': 'error',
      'ember/template-require-valid-alt-text': 'error',
    },
  },
  {
    files: ['app/**/*.rendering-test.gts'],
    rules: {
      // The plugin recognizes tests by directory. Briquettes keeps rendering tests beside components.
      'ember/no-test-support-import': 'off',
    },
  },
  {
    files: ['tests/release-browser-test.mjs'],
    rules: {
      // Playwright uses array values to configure worker-scoped fixtures.
      'ember/avoid-leaking-state-in-ember-objects': 'off',
    },
  },
];
