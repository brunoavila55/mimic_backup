import js from '@eslint/js'
import jsxA11y from 'eslint-plugin-jsx-a11y'
import reactHooks from 'eslint-plugin-react-hooks'
import globals from 'globals'

// Core ESLint does not count <Name /> as a use of Name.
const jsxUsesVars = {
  create: (context) => ({
    JSXOpeningElement(node) {
      let n = node.name
      while (n.type === 'JSXMemberExpression') n = n.object
      if (n.type === 'JSXIdentifier') context.sourceCode.markVariableAsUsed(n.name, node)
    },
  }),
}
const network = (config) => ({ ...config, files: ['src/network/**/*.{js,jsx}'] })

export default [
  { ignores: ['dist', 'coverage'] },
  js.configs.recommended,
  network(jsxA11y.flatConfigs.recommended),
  network(reactHooks.configs.flat['recommended-latest'] ?? reactHooks.configs.flat.recommended),
  {
    files: ['**/*.{js,jsx}'],
    plugins: { local: { rules: { 'jsx-uses-vars': jsxUsesVars } } },
    rules: { 'local/jsx-uses-vars': 'error' },
    languageOptions: {
      globals: { ...globals.browser, ...globals.node, ...globals.vitest },
      parserOptions: { ecmaVersion: 'latest', ecmaFeatures: { jsx: true }, sourceType: 'module' },
    },
  },
  {
    files: ['src/**/*.{js,jsx}'],
    ignores: ['src/network/**'],
    plugins: { 'react-hooks': reactHooks },
    rules: { 'react-hooks/rules-of-hooks': 'error', 'react-hooks/exhaustive-deps': 'warn' },
  },
]
