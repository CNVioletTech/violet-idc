import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import { describe, expect, it } from 'vitest';

import { enBiz } from '#/adm/i18n/lang/en-biz';

import {
  checkSetStatus,
  defaultTarget,
  realNameStatusTag,
  realNameStatusText,
  REASON_MAX,
  SETTABLE_STATUS,
  targetAllowed,
  targetHint,
} from './realname-status';

/**
 * 「设置实名状态」弹窗背后的规则（2.6.0.0 需求表 #12 第 1 条，两个版本都有）。
 * 状态：0 未实名 / 1 已实名 / 2 审核中 / 3 认证失败；手工只能设成 0 或 1，必须填原因（最多 200 字）。
 */
describe('设置实名状态的规则', () => {
  it('只有两个能设的状态：已实名（1）在前，未实名（0）在后', () => {
    expect(SETTABLE_STATUS.map((o) => [o.value, o.text])).toEqual([
      [1, '已实名'],
      [0, '未实名'],
    ]);
  });

  it('默认选和当前相反的：已实名的默认设成未实名，其余（未实名、审核中、认证失败）默认设成已实名', () => {
    expect(defaultTarget(1)).toBe(0);
    expect(defaultTarget(0)).toBe(1);
    expect(defaultTarget(2)).toBe(1);
    expect(defaultTarget(3)).toBe(1);
    // 接口没回状态、回的是字符串
    expect(defaultTarget(undefined)).toBe(1);
    expect(defaultTarget('1')).toBe(0);
  });

  it('当前已经是它的那个选项不能选；审核中、认证失败的两个都能选', () => {
    expect(targetAllowed(1, 1)).toBe(false);
    expect(targetAllowed(1, 0)).toBe(true);
    expect(targetAllowed(0, 0)).toBe(false);
    expect(targetAllowed(0, 1)).toBe(true);
    for (const current of [2, 3]) {
      expect(targetAllowed(current, 0)).toBe(true);
      expect(targetAllowed(current, 1)).toBe(true);
    }
  });

  it('提交前检查：要选 0 或 1、不能和当前一样、原因必填（只有空白也算没填）', () => {
    expect(checkSetStatus(0, 2, '原因')).toBe('请选择要设成已实名还是未实名');
    expect(checkSetStatus(0, undefined, '原因')).toBe(
      '请选择要设成已实名还是未实名',
    );
    expect(checkSetStatus(1, 1, '原因')).toBe('当前已经是这个状态，不用再设');
    expect(checkSetStatus(0, 1, '')).toBe('请填写原因');
    expect(checkSetStatus(0, 1, ' \n\t ')).toBe('请填写原因');
    expect(checkSetStatus(0, 1, '线下核对过营业执照原件')).toBe('');
    expect(checkSetStatus(2, 0, '材料不清楚')).toBe('');
  });

  it('原因最多 200 个字：按字数不按字节，首尾空白不算', () => {
    expect(REASON_MAX).toBe(200);
    expect(checkSetStatus(0, 1, '字'.repeat(200))).toBe('');
    expect(checkSetStatus(0, 1, `  ${'字'.repeat(200)}  `)).toBe('');
    expect(checkSetStatus(0, 1, '字'.repeat(201))).toBe('原因最多 200 个字');
    // 一个表情是一个字
    expect(checkSetStatus(0, 1, '😀'.repeat(200))).toBe('');
  });

  it('说明：商业版审核中的客户，设成已实名等于手工通过，设成未实名是从待审批里拿掉', () => {
    expect(targetHint(2, 1, true)).toContain('等于手工通过');
    expect(targetHint(2, 0, true)).toContain('从待审批里拿掉');
  });

  it('说明：商业版其余情况讲下单拦不拦；设成未实名时讲明已经买的不受影响', () => {
    expect(targetHint(0, 1, true)).toContain('不再因为没实名被拦');
    expect(targetHint(3, 1, true)).toContain('不再因为没实名被拦');
    const off = targetHint(1, 0, true);
    expect(off).toContain('要先完成认证才能下单');
    expect(off).toContain('已经买的不受影响');
  });

  it('说明：社区版下单不按实名拦，一律只说这个状态只作为记录（没有待审批，不提它）', () => {
    for (const current of [0, 1, 2, 3]) {
      for (const target of [0, 1]) {
        const hint = targetHint(current, target, false);
        expect(hint).toBe('这一版下单不按实名拦，这个状态只作为记录。');
        expect(hint).not.toContain('待审批');
      }
    }
  });

  it('状态标签的字和颜色：和租户列表用的是同一份对照表；不认识的值显示成「-」、灰色', () => {
    expect([0, 1, 2, 3].map((s) => realNameStatusText(s))).toEqual([
      '未实名',
      '已实名',
      '审核中',
      '认证失败',
    ]);
    expect([0, 1, 2, 3].map((s) => realNameStatusTag(s))).toEqual([
      'info',
      'success',
      'warning',
      'danger',
    ]);
    expect(realNameStatusText(9)).toBe('-');
    expect(realNameStatusTag(9)).toBe('info');
    expect(realNameStatusText(undefined)).toBe('-');
    expect(realNameStatusTag(undefined)).toBe('info');
  });
});

/**
 * 待定单 #18：实名状态全站只叫「已实名 / 未实名」（另外两个是「审核中」「认证失败」），不再有「已××证 / 未××证」那一套。
 * 状态标签的字来自后端生成的对照表（adm/api/smart/enums.generated.ts），客户端自己的页面、弹窗、提示、英文词表的 key 都跟着统一。
 */
describe('实名状态的叫法统一成「已实名 / 未实名」', () => {
  // 旧叫法拼出来写，免得这份测试自己被扫到
  const OLD = ['已', '未'].map((x) => `${x}认证`);
  const src = path.join(path.dirname(fileURLToPath(import.meta.url)), '..');
  const sources = (dir: string, out: string[] = []): string[] => {
    for (const e of fs.readdirSync(dir, { withFileTypes: true })) {
      const p = path.join(dir, e.name);
      if (e.isDirectory()) sources(p, out);
      else if (/\.(?:ts|vue)$/.test(e.name)) out.push(p);
    }
    return out;
  };

  it('状态标签：0 未实名、1 已实名，英文是 Not verified / Verified', () => {
    expect([0, 1].map((s) => realNameStatusText(s))).toEqual([
      '未实名',
      '已实名',
    ]);
    const en = enBiz as Record<string, string>;
    expect([en['未实名'], en['已实名']]).toEqual(['Not verified', 'Verified']);
  });

  it('源码（页面、接口封装、注释、英文词表的 key）里不再有旧叫法', () => {
    // 不是说实名状态的两处：微信的「已××证服务号」；生成的对照表里引的是后端 proto 注释的原话（说它写反了）
    const allowed = (file: string, line: string) =>
      line.includes(`${OLD[0]}服务号`) ||
      (file.endsWith('enums.generated.ts') && line.includes('写反'));
    const hits: string[] = [];
    for (const file of sources(src)) {
      const lines = fs.readFileSync(file, 'utf8').split('\n');
      for (const [i, line] of lines.entries()) {
        if (OLD.some((w) => line.includes(w)) && !allowed(file, line))
          hits.push(`${path.relative(src, file)}:${i + 1}`);
      }
    }
    expect(hits).toEqual([]);
  });
});
