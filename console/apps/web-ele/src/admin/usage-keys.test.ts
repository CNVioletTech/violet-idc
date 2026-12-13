import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import { afterEach, describe, expect, it } from 'vitest';

import { enBiz } from '#/adm/i18n/lang/en-biz';
import { enConsole, enPageTitle } from '#/adm/i18n/lang/en-console';

import { locale, pageTitle, setLocale, t, USAGE_ZH } from './kit/i18n';

/**
 * 同一个中文按用法分开的词条（t('按钮:停用')）：中文那一份在 admin/kit/i18n.ts 的 USAGE_ZH，
 * 英文在 en-console.ts。漏登记一边，中文下会把「按钮:停用」原样露给人看，所以守着。
 */
const USAGE_KEY = /^(?:按钮|单据|探测):/;
const src = path.join(path.dirname(fileURLToPath(import.meta.url)), '..');

/** 页面里写到的带用法前缀的 key（t('按钮:停用')、状态表里的 text: '探测:正常'） */
function usedKeys() {
  const used = new Set<string>();
  const walk = (dir: string) => {
    for (const f of fs.readdirSync(dir, { withFileTypes: true })) {
      const p = path.join(dir, f.name);
      if (f.isDirectory()) walk(p);
      else if (/\.(?:vue|ts)$/.test(f.name) && !f.name.endsWith('.test.ts')) {
        const code = fs.readFileSync(p, 'utf8');
        for (const m of code.matchAll(/'((?:按钮|单据|探测):[^']+)'/g))
          used.add(m[1]!);
      }
    }
  };
  walk(src);
  return [...used].toSorted();
}

afterEach(() => {
  locale.value = 'zh_CN';
});

describe('按用法分开的词条', () => {
  it('中文、英文两边一一对上，页面里用到的都登记了', () => {
    const zh = Object.keys(USAGE_ZH).toSorted();
    const en = Object.keys(enConsole)
      .filter((k) => USAGE_KEY.test(k))
      .toSorted();
    expect(en).toEqual(zh);
    expect(usedKeys()).toEqual(zh);
    // 中文就是冒号后面那几个字
    for (const [k, v] of Object.entries(USAGE_ZH))
      expect(k.replace(USAGE_KEY, '')).toBe(v);
  });

  it('中文下显示的字没变；英文下按钮是动作、状态是状态', async () => {
    expect(t('按钮:停用')).toBe('停用');
    expect(t('按钮:冻结')).toBe('冻结');
    expect(t('单据:订单')).toBe('订单');
    await setLocale('en');
    expect([t('按钮:冻结'), t('冻结')]).toEqual(['Freeze', 'Frozen']);
    expect([t('按钮:停用'), t('停用')]).toEqual(['Disable', 'Disabled']);
    expect([t('按钮:启用'), t('启用')]).toEqual(['Enable', 'Enabled']);
    expect([t('按钮:上架'), t('上架')]).toEqual(['Put on sale', 'On sale']);
    expect([t('按钮:下架'), t('下架')]).toEqual(['Unlist', 'Unlisted']);
    expect([t('单据:订单'), t('订单')]).toEqual(['Order', 'Orders']);
    expect([t('探测:正常'), t('正常')]).toEqual(['Operational', 'Active']);
  });

  it('页面名：英文下用复数，同名的字段、角色名还是单数；中文不变', async () => {
    expect(pageTitle('管理员')).toBe('管理员');
    await setLocale('en');
    expect([pageTitle('管理员'), t('管理员')]).toEqual(['Admins', 'Admin']);
    expect([pageTitle('镜像'), t('镜像')]).toEqual(['Images', 'Image']);
    expect([pageTitle('接入点'), t('接入点')]).toEqual([
      'Endpoints',
      'Endpoint',
    ]);
    expect([pageTitle('渠道码'), t('渠道码')]).toEqual([
      'Channel codes',
      'Channel code',
    ]);
    // 没有专门页面名的照普通词条
    expect(pageTitle('订单管理')).toBe('Orders');
    // 页面名表里的每一条，普通词表里也得有（菜单英文覆盖的单测按普通词表查）
    for (const k of Object.keys(enPageTitle))
      expect([k, k in { ...enBiz, ...enConsole }]).toEqual([k, true]);
  });
});
