import ember from 'eslint-plugin-ember/recommended';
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
  {
    files: ['**/*.gts'],
    languageOptions: { parser: ember.parser },
  },
];
