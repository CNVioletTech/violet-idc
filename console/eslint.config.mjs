import { defineConfig } from '@vben/eslint-config';

export default defineConfig([
  {
    // 从旧控制台搬来的管理后台页面，保持原来的写法
    ignores: [
      'apps/web-ele/src/adm/**',
      'apps/web-ele/public/**',
      'scripts-local/**',
      'apps/web-ele/src/utils/spec-rules.ts',
      'apps/web-ele/src/utils/use-spec-rules.ts',
    ],
  },
  {
    // 模板的换行和缩进由 oxfmt 管。这两条规则和它对「行内元素换行」的排法相反，
    // 开着的话两个工具会来回改同一处
    files: ['apps/web-ele/**/*.vue', 'apps/web-ele/**/*.ts'],
    rules: {
      // 这条要求给嵌套的三元表达式加括号，oxfmt 又会把括号去掉
      'unicorn/no-nested-ternary': 'off',
      'vue/html-closing-bracket-newline': 'off',
      'vue/multiline-html-element-content-newline': 'off',
    },
  },
]);
