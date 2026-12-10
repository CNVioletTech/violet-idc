import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import { describe, expect, it } from 'vitest';

import { enBiz } from '#/adm/i18n/lang/en-biz';
import { enConsole } from '#/adm/i18n/lang/en-console';
import enRealname from '#/adm/i18n/lang/en-realname';

import { adminGroups } from './menu';
import { PRESETS } from './shell/presets';

/**
 * 后台切成英文时，菜单（13 个菜单组、87 项、页签、审批中心的各类）、设置总览、外观预设的每一句都有译文。
 * 只算两个版本都在的词表（两份公共的，加实名状态那一份）；别的页面专用词表有的只在商业版，菜单上的名字不能指望它们。
 */
const dict: Record<string, string> = {
  ...enBiz,
  ...enConsole,
  ...(enRealname as Record<string, string>),
};
const here = path.dirname(fileURLToPath(import.meta.url));
const read = (file: string) =>
  fs.readFileSync(path.join(here, '..', file), 'utf8');
const hasChinese = (s: string) => /[一-鿿]/.test(s);
/** 词表里没有的句子。译成空串的算有（单位「个」英文里不写，是特意留空的） */
const missing = (keys: Iterable<string>) =>
  [...new Set(keys)].filter((k) => hasChinese(k) && !(k in dict));

describe('英文词条：后台菜单', () => {
  it('13 个菜单组和「工作台」都有译文', () => {
    expect(missing(['工作台', ...adminGroups.map((g) => g.title)])).toEqual([]);
    expect(adminGroups).toHaveLength(13);
  });

  it('每个菜单项、详情页、页签、审批中心的各类都有译文', () => {
    const titles = adminGroups.flatMap((g) =>
      g.pages.flatMap((p) => [
        p.title,
        ...(p.tabs ?? []).map((t) => t.title),
        ...(p.kinds ?? []).map((k) => k.title),
      ]),
    );
    expect(titles.length).toBeGreaterThan(95);
    expect(missing(titles)).toEqual([]);
    // 菜单上的名字不能译成空的
    expect(titles.filter((k) => !dict[k]?.trim())).toEqual([]);
  });

  it('改回经典版叫法的 8 个名字、拆回来的页面名字，译文都在', () => {
    for (const k of [
      '代理商管理',
      '分类与资源类型',
      '订单管理',
      '账单管理',
      '开票管理',
      '工单管理',
      '角色管理',
      '风控管理',
      '租户管理',
      '用户管理',
      '站内消息',
      '网站公告',
      '服务状态',
      '系统监控',
      '设置总览',
    ]) {
      expect([k, !!dict[k]]).toEqual([k, true]);
    }
  });
});

describe('英文词条：设置总览', () => {
  /** 清单里写在代码里的每一句（名称、说明、组标题、单位、选项名）：settings-overview.ts 里带中文的字符串 */
  const literals = () => {
    const code = read('admin/settings-overview.ts')
      .split('\n')
      .filter((line) => !/^\s*(?:\/\/|\*|\/\*)/.test(line))
      .join('\n');
    return [...code.matchAll(/'((?:\\.|[^'\\])*)'/g)]
      .map((m) => m[1]!)
      .filter((s) => hasChinese(s));
  };
  /** 和 scripts-local/i18n-coverage.mjs 认的写法一样：t('…')，跨行的也算 */
  const calls = (file: string) =>
    [...read(file).matchAll(/\bt\(\s*(['"`])((?:\\.|(?!\1).)*)\1/gs)].map(
      (m) => m[2]!,
    );

  it('清单里写在代码里的每一句都有译文', () => {
    const all = literals();
    expect(all.length).toBeGreaterThan(80);
    expect(all).toContain('欠费宽限期');
    expect(all).toContain('界面上改不了的（只能改环境变量或写死在程序里）');
    expect(missing(all)).toEqual([]);
  });

  it('页面上的每一句（搜索框、提示、现在的值、去修改）都有译文', () => {
    const used = calls('views/admin/sys/settings.vue');
    expect(used).toContain('去修改');
    expect(used.length).toBeGreaterThan(15);
    expect(missing(used)).toEqual([]);
  });

  it('系统配置页补的两句、菜单定制页的换算提示都有译文', () => {
    for (const k of [
      '可以留空：说明里写着「留空」的配置，留空就是用默认值',
      '没有找到配置「{v1}」',
    ]) {
      expect([k, read('adm/views/sys/configs/index.vue').includes(k)]).toEqual([
        k,
        true,
      ]);
      expect([k, !!dict[k]]).toEqual([k, true]);
    }
    const notice = calls('adm/views/sys/menu-custom/index.vue').find((k) =>
      k.startsWith('后台菜单已改回经典版的排法'),
    );
    expect(notice).toBeTruthy();
    expect(missing([notice!])).toEqual([]);
  });
});

describe('英文词条：外观设置面板', () => {
  it('「常用布局」的每个预设名都有译文', () => {
    expect(missing(PRESETS.map((p) => p.label))).toEqual([]);
  });
});
