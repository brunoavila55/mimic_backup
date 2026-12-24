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

export default [
  { ignores: ['dist', 'public', 'node_modules'] },
  js.configs.recommended,
  jsxA11y.flatConfigs.recommended,
  reactHooks.configs.flat['recommended-latest'] ?? reactHooks.configs.flat.recommended,
  {
    files: ['**/*.{js,jsx}'],
    plugins: { local: { rules: { 'jsx-uses-vars': jsxUsesVars } } },
    rules: { 'local/jsx-uses-vars': 'error' },
    languageOptions: {
      globals: { ...globals.browser, ...globals.node, ...globals.vitest },
      parserOptions: { ecmaFeatures: { jsx: true } },
    },
  },
]
