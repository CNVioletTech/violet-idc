import { oxlintConfig } from '@vben/oxlint-config';

import { defineConfig } from 'oxlint';

export default defineConfig({
  ...oxlintConfig,
  ignorePatterns: [
    ...(oxlintConfig.ignorePatterns ?? []),
    // 从旧控制台搬来的管理后台页面，保持原来的写法
    'apps/web-ele/src/adm/**',
    'apps/web-ele/public/**',
    'scripts-local/**',
    // 规格组合规则的计算：和管理后台用的是同一份，从旧控制台原样搬来
    'apps/web-ele/src/utils/spec-rules.ts',
    'apps/web-ele/src/utils/use-spec-rules.ts',
  ],
  rules: {
    ...oxlintConfig.rules,
    // 这个项目开着 noUncheckedIndexedAccess，按下标取数组元素的结果都带 undefined；
    // 已经用长度或循环条件保证存在的地方，用 ! 标明比到处写多余的判断清楚
    'typescript/no-non-null-assertion': 'off',
  },
});
