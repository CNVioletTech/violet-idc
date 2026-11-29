import { defineConfig } from '@vben/oxfmt-config';

export default defineConfig({
  ignorePatterns: [
    'dist',
    'dev-dist',
    '.local',
    '.claude',
    '.agent',
    '.agents',
    '.codex',
    '.output.js',
    'node_modules',
    '.nvmrc',
    'coverage',
    'CODEOWNERS',
    '.nitro',
    '.output',
    '**/*.svg',
    '**/*.sh',
    'public',
    '.npmrc',
    '*-lock.yaml',
    'skills-lock.json',
    // 从旧控制台搬来的管理后台页面，保持原来的排版
    'apps/web-ele/src/adm',
    'scripts-local',
    'apps/web-ele/src/utils/spec-rules.ts',
    'apps/web-ele/src/utils/use-spec-rules.ts',
  ],
});
