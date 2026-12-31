// Flat config. The rules that matter here are the ones that catch what a
// typecheck does not: a floating promise in a screen, an `any` that slipped in,
// a console call that would put an error — and one day a key — into logcat, a
// text written in the code instead of the catalog, and a hook placed where React
// will not always reach it.
import js from '@eslint/js';
import i18next from 'eslint-plugin-i18next';
import reactHooks from 'eslint-plugin-react-hooks';
import tseslint from 'typescript-eslint';

// Props a person sees, or a screen reader reads out: React Native's, then our
// own components'.
const shownProps = [
  'accessibilityHint',
  'accessibilityLabel',
  'placeholder',
  'title',
  'detail',
  'label',
  'message',
  'saveLabel',
  'text',
  'what',
  'why',
];

// Texts that are the same in every language: the product's name, addresses, and
// anything with no letter in it.
const sameEverywhere = [/^\P{L}*$/u, /^TwoPlacePaste$/, /^https:\/\/\S+$/];

const inCatalog = 'Text belongs in src/locales/en.json; show it with t()';

export default tseslint.config(
  { ignores: ['node_modules/**', 'android/**', 'src/protocol/gen/**', 'coverage/**'] },
  js.configs.recommended,
  ...tseslint.configs.recommendedTypeChecked,
  {
    languageOptions: {
      parserOptions: { projectService: true, tsconfigRootDir: import.meta.dirname },
      globals: {
        console: 'readonly',
        fetch: 'readonly',
        setTimeout: 'readonly',
        clearTimeout: 'readonly',
        queueMicrotask: 'readonly',
        WebSocket: 'readonly',
        MessageEvent: 'readonly',
        CloseEvent: 'readonly',
        Crypto: 'readonly',
        __dirname: 'readonly',
        require: 'readonly',
        module: 'writable',
      },
    },
    plugins: { 'react-hooks': reactHooks },
    rules: {
      // The screens return early to show the camera, so a hook written below
      // that return disappears on the render where the scanner opens. React
      // calls that "rendered fewer hooks than expected" and unmounts the
      // screen; nothing else in this toolchain catches it, because it is
      // perfectly valid TypeScript.
      'react-hooks/rules-of-hooks': 'error',
      // The log is part of the threat model (docs/internal/conventions.md §2): this app
      // has no logger of its own, and console output on Android is logcat,
      // which every app on the device with the right tooling can read.
      'no-console': 'error',
      '@typescript-eslint/no-explicit-any': 'error',
      '@typescript-eslint/no-floating-promises': 'error',
      '@typescript-eslint/no-non-null-assertion': 'error',
      // An `async` method that happens to have nothing to await is how a
      // synchronous implementation satisfies an asynchronous port — the
      // in-memory store, the iOS clipboard. That is not a defect.
      '@typescript-eslint/require-await': 'off',
    },
  },
  {
    files: ['src/app/**/*.{ts,tsx}'],
    ignores: ['**/__tests__/**'],
    plugins: { i18next },
    rules: {
      // Every text comes from en.json by its key, or it can never be shown in
      // another language (docs/internal/plans/localization.md §4.4). This sees
      // the text between tags and in the props above, whether it is written
      // there directly or picked by a condition. It cannot see one that is put
      // in a variable first.
      'i18next/no-literal-string': [
        'error',
        {
          mode: 'jsx-only',
          'jsx-attributes': { include: shownProps.map((name) => `^${name}$`) },
          'jsx-components': { exclude: [] },
          words: { exclude: sameEverywhere },
          'should-validate-template': true,
          message: inCatalog,
        },
      ],
      // The same for a dialog of the system's and for an error worded for the
      // user, neither of which is JSX.
      'no-restricted-syntax': [
        'error',
        ...[
          "CallExpression[callee.object.name='Alert'][callee.property.name='alert']",
          "NewExpression[callee.name='UserError']",
        ].flatMap((where) => [
          { selector: `${where} > :matches(Literal[value=/\\p{L}/u], TemplateLiteral).arguments`, message: inCatalog },
          {
            selector: `${where} > ConditionalExpression.arguments > :matches(Literal[value=/\\p{L}/u], TemplateLiteral)`,
            message: inCatalog,
          },
        ]),
        {
          selector:
            "CallExpression[callee.object.name='Alert'] Property[key.name='text'] > :matches(Literal, TemplateLiteral).value",
          message: inCatalog,
        },
      ],
    },
  },
  {
    // Tests may assert on a vector field the fixture guarantees is present.
    files: ['**/__tests__/**', '**/*.test.ts'],
    rules: { '@typescript-eslint/no-non-null-assertion': 'off' },
  },
  {
    // Config files and the interop script are plain JavaScript: no type
    // information to lint with, and the script is a command-line tool whose
    // output is the point.
    files: ['**/*.js', '**/*.mjs'],
    ...tseslint.configs.disableTypeChecked,
    rules: {
      ...tseslint.configs.disableTypeChecked.rules,
      'no-console': 'off',
      '@typescript-eslint/no-require-imports': 'off',
    },
  },
);
