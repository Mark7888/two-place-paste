// Flat config. The rules that matter here are the ones that catch what a
// typecheck does not: a text written in the code instead of the catalog, a
// floating promise, and a hook placed where React will not always reach it.
import js from "@eslint/js";
import i18next from "eslint-plugin-i18next";
import reactHooks from "eslint-plugin-react-hooks";
import tseslint from "typescript-eslint";

// Attributes a person sees, or a screen reader reads out.
const shownAttributes = [
  "alt",
  "aria-description",
  "aria-label",
  "aria-placeholder",
  "aria-roledescription",
  "aria-valuetext",
  "label",
  "placeholder",
  "title",
  // Our own components' props that end up on the screen.
  "labels",
  "note",
  "saveLabel",
  "summary",
  "what",
];

// Texts that are the same in every language: the product's name, examples of
// what goes into a field, and anything with no letter in it.
const sameEverywhere = [
  /^\P{L}*$/u,
  /^TwoPlacePaste$/,
  /^https:\/\/\S+$/,
  /^a1b2c3d$/,
  /^github_pat_…$/,
];

export default tseslint.config(
  { ignores: ["node_modules/**", "dist/**"] },
  js.configs.recommended,
  {
    files: ["src/**/*.{ts,tsx}"],
    extends: [...tseslint.configs.recommendedTypeChecked],
    languageOptions: {
      parserOptions: { projectService: true, tsconfigRootDir: import.meta.dirname },
    },
    plugins: { i18next, "react-hooks": reactHooks },
    rules: {
      // Every text comes from en.json by its key, or it can never be shown in
      // another language (docs/internal/plans/localization.md §4.2). This sees
      // the text between tags and in the attributes above, whether it is
      // written there directly or picked by a condition. It cannot see one
      // that is put in a variable first.
      "i18next/no-literal-string": [
        "error",
        {
          mode: "jsx-only",
          "jsx-attributes": { include: shownAttributes.map((name) => `^${name}$`) },
          "jsx-components": { exclude: [] },
          words: { exclude: sameEverywhere },
          "should-validate-template": true,
          message: "Text belongs in desktop/internal/i18n/locales/en.json; show it with t()",
        },
      ],
      "react-hooks/rules-of-hooks": "error",
      "@typescript-eslint/no-explicit-any": "error",
      "@typescript-eslint/no-floating-promises": "error",
      // An async callback passed as a prop handles its own errors here.
      "@typescript-eslint/no-misused-promises": ["error", { checksVoidReturn: { attributes: false } }],
      // TypeScript checks this already, and knows the browser's globals.
      "no-undef": "off",
    },
  },
  {
    // Build scripts are plain JavaScript run by Node.
    files: ["*.js", "scripts/**/*.mjs"],
    languageOptions: { globals: { console: "readonly", process: "readonly", URL: "readonly" } },
  },
);
