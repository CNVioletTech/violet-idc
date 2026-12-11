import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import { describe, expect, it } from 'vitest';

import { linkParts, parseReleaseNotes, skippedVersions } from './release-notes';

/**
 * 授权服务器检查更新返回的 notes（纯文本）按四块拆开：
 *  - 块标题固定四种：【新增功能】【问题修复】【优化】【升级注意事项】，条目以「数字. 」开头；
 *  - 第一条「—— 以下是」分隔线之前是这一版的，之后是历史（每条分隔线起一段）；
 *  - 认不出来（老格式，比如 2.5.0.2 的【2.5.0.2 新增】）就整段原文，不能报错、不能空白。
 * 样例是 2.5.0.3 线上发布记录里的原文（reports/release-2.5.0.3/NOTES-2.5.0.3-*.v2.txt）。
 */
const here = path.dirname(fileURLToPath(import.meta.url));
const sample = (name: string) =>
  fs.readFileSync(path.join(here, 'release-notes-samples', name), 'utf8');
const PRO = sample('2.5.0.3-pro.txt');
const COMMUNITY = sample('2.5.0.3-community.txt');

const shape = (notes: string) =>
  parseReleaseNotes(notes).current.sections.map((s) => ({
    nos: s.items.map((i) => i.no),
    title: s.title,
  }));

describe('更新说明按四块解析', () => {
  it('2.5.0.3 商业版：问题修复 1–4、升级注意事项 5–9，条目文字原样', () => {
    const { current } = parseReleaseNotes(PRO);
    expect(shape(PRO)).toEqual([
      { nos: [1, 2, 3, 4], title: '问题修复' },
      { nos: [5, 6, 7, 8, 9], title: '升级注意事项' },
    ]);
    expect(current.sections[0]!.kind).toBe('fix');
    expect(current.sections[1]!.kind).toBe('notice');
    expect(current.sections[0]!.items[0]!.text).toBe(
      '修复易支付付款不到账、充值单一直待支付的问题，升级后付款会自动到账；以前没到账的订单见下方处理。',
    );
    expect(current.sections[1]!.items[4]!.text).toBe(
      '电脑上支付宝付款若跳到 notFound 页面，多半是浏览器登着支付宝商户账号，换无痕窗口或退出商户账号再付即可。',
    );
    // 这一版的原文不带分隔线和历史
    expect(current.raw.startsWith('【问题修复】')).toBe(true);
    expect(current.raw).not.toContain('以下是');
    expect(current.raw).not.toContain('2.5.0.2');
  });

  it('2.5.0.3 社区版：问题修复 1–3、升级注意事项 4–6', () => {
    expect(shape(COMMUNITY)).toEqual([
      { nos: [1, 2, 3], title: '问题修复' },
      { nos: [4, 5, 6], title: '升级注意事项' },
    ]);
  });

  it('分隔线之后是历史：每条分隔线起一段，段名取分隔线上的字；老格式的段认不出块，留原文', () => {
    const { history } = parseReleaseNotes(PRO);
    expect(history.map((h) => h.title)).toEqual([
      '以下是 2.5.0.2 的内容',
      '以下是 2.5.0.0、2.5.0.1 的内容，从 2.4 直接升上来的请一并看',
    ]);
    expect(history.every((h) => h.sections.length === 0)).toBe(true);
    expect(history[0]!.raw.startsWith('【2.5.0.2 新增】')).toBe(true);
    expect(history[0]!.raw).toContain(
      '- 刚买、还在开通的实例显示成「开通中」，不再显示成「运行中」或「已过期」',
    );
    expect(history[1]!.raw.startsWith('- 2.5.0.1：')).toBe(true);
    // 拆完一个字都不少：这一版 + 各段历史（加上分隔线）拼回去就是原文
    const joined = [
      parseReleaseNotes(PRO).current.raw,
      ...history.map((h) => `—— ${h.title} ——\n${h.raw}`),
    ].join('\n\n');
    const squash = (s: string) => s.replaceAll(/\s+/g, '');
    expect(squash(joined)).toBe(squash(PRO));
  });

  it('老格式（2.5.0.2 那种【2.5.0.2 新增】+「- 」条目）整段认不出：不分块，原文整段留着', () => {
    const old = parseReleaseNotes(PRO).history[0]!.raw;
    const { current, history } = parseReleaseNotes(old);
    expect(current.sections).toEqual([]);
    expect(current.raw).toBe(old);
    expect(history).toEqual([]);
  });

  it('四块不按顺序写、编号写乱了：按 新增功能 → 问题修复 → 优化 → 升级注意事项 排，编号从 1 连续往下', () => {
    const notes = [
      '【升级注意事项】',
      '1. 升级后到「系统管理 › 在线更新」看一眼版本号。',
      '',
      '【优化】',
      '7. 订单列表打开更快。',
      '',
      '【新增功能】',
      '1. 支持一键扩容系统盘。',
      '2. 支持运行中做快照。',
      '',
      '【问题修复】',
      '1. 修复租户配额被清空的问题。',
    ].join('\n');
    expect(shape(notes)).toEqual([
      { nos: [1, 2], title: '新增功能' },
      { nos: [3], title: '问题修复' },
      { nos: [4], title: '优化' },
      { nos: [5], title: '升级注意事项' },
    ]);
    expect(parseReleaseNotes(notes).current.sections[3]!.items[0]!.text).toBe(
      '升级后到「系统管理 › 在线更新」看一眼版本号。',
    );
  });

  it('没内容的块不要：只有标题没有条目的块去掉', () => {
    const notes = '【新增功能】\n\n【问题修复】\n1. 修好了一个问题。\n';
    expect(shape(notes)).toEqual([{ nos: [1], title: '问题修复' }]);
  });

  it('条目折行：下一行不是新条目也不是块标题，接在上一条后面', () => {
    const notes =
      '【升级注意事项】\n1. 在线扩容系统盘需要客户机启用 QEMU Guest Agent；\n   Linux 需使用普通 ext4/XFS 根分区。\n2. 恢复快照前需先关机。';
    const items = parseReleaseNotes(notes).current.sections[0]!.items;
    expect(items.map((i) => i.text)).toEqual([
      '在线扩容系统盘需要客户机启用 QEMU Guest Agent；\nLinux 需使用普通 ext4/XFS 根分区。',
      '恢复快照前需先关机。',
    ]);
  });

  it('换行是 Windows 的、编号用全角点或顿号都认；版本号开头的行（2.5.0.3 …）不当成条目', () => {
    const notes =
      '【问题修复】\r\n1．全角点。\r\n2、顿号。\r\n3.没有空格。\r\n2.5.0.3 里修的，接在上一条后面\r\n';
    const items = parseReleaseNotes(notes).current.sections[0]!.items;
    expect(items.map((i) => [i.no, i.text])).toEqual([
      [1, '全角点。'],
      [2, '顿号。'],
      [3, '没有空格。\n2.5.0.3 里修的，接在上一条后面'],
    ]);
  });

  it('顿号后面紧跟数字的条目（「3、2.6 新增…」「4、8 个菜单名…」）照样是一条；只有半角点后面紧跟数字的（2.5.0.3）不算', () => {
    // 2.6.0.1 发版原稿（reports/release-2.6.0.1/NOTES-2.6.0.1-pro.head.txt）就是这样写的
    const draft = [
      '【新增功能】',
      '1、管理后台菜单改回左侧一列。',
      '2、把 2.6.0.0 合并的页面拆回一项一页。',
      '3、2.6 新增页面归入原有菜单组。',
      '4、8 个菜单名改回经典版叫法。',
      '5、「设置中心」改为「设置总览」。',
      '',
      '【问题修复】',
      '6、修复系统配置里值不能留空的问题。',
    ].join('\n');
    const items = parseReleaseNotes(draft).current.sections.flatMap(
      (s) => s.items,
    );
    expect(items.map((i) => i.no)).toEqual([1, 2, 3, 4, 5, 6]);
    expect(items[2]!.text).toBe('2.6 新增页面归入原有菜单组。');
    expect(items[3]!.text).toBe('8 个菜单名改回经典版叫法。');
    // 块里第一条就是数字开头：这一版照样分块，不整段退回原文
    const first = parseReleaseNotes(
      '【升级注意事项】\n1、7 天内的订单会自动关闭。\n2、别的。',
    ).current.sections;
    expect(first.map((s) => s.items.map((i) => i.text))).toEqual([
      ['7 天内的订单会自动关闭。', '别的。'],
    ]);
  });

  it.each([
    ['块标题前面有开场白', '这一版修了几个问题：\n【问题修复】\n1. 修好了。'],
    [
      '夹着老格式的块标题',
      '【问题修复】\n1. 修好了。\n【2.5.0.4 新增】\n- 加了一个功能',
    ],
    ['块里第一行不是编号', '【问题修复】\n- 修好了。'],
    ['没有块标题', '1. 没有块标题。\n2. 还是没有。'],
  ])('有认不出的东西（%s）就整段原文，不丢字', (_why, notes) => {
    const { current } = parseReleaseNotes(notes);
    expect(current.sections).toEqual([]);
    expect(current.raw).toBe(notes.trim());
  });

  it('空的、null、只有空白：不报错，什么都没有', () => {
    for (const notes of ['', '   \n\n', null, undefined]) {
      const r = parseReleaseNotes(notes);
      expect(r.current.raw).toBe('');
      expect(r.current.sections).toEqual([]);
      expect(r.history).toEqual([]);
    }
  });

  it('分隔线的破折号写成 --、—、–– 都认；只有分隔线后面的才算历史', () => {
    const notes =
      '【优化】\n1. 更快了。\n\n-- 以下是 2.5.0.3 的内容 --\n【问题修复】\n1. 旧的修复。\n\n— 以下是 2.5.0.2 的内容 —\n老格式的字';
    const r = parseReleaseNotes(notes);
    expect(r.current.sections.map((s) => s.title)).toEqual(['优化']);
    expect(r.history.map((h) => h.title)).toEqual([
      '以下是 2.5.0.3 的内容',
      '以下是 2.5.0.2 的内容',
    ]);
    // 历史里新格式的段也照样分块（在线更新页的完整更新日志用）
    expect(r.history[0]!.sections.map((s) => s.title)).toEqual(['问题修复']);
    expect(r.history[1]!.sections).toEqual([]);
    expect(r.history[1]!.raw).toBe('老格式的字');
  });
});

describe('跨版本升级时中间跳过的版本（分隔线上写的、比当前版本新的）', () => {
  // 2.6.0.1 的说明：分隔线后面依次是 2.6.0.0、2.5.0.5、2.5.0.4……
  const notes = [
    '【问题修复】',
    '1、这一版的修复。',
    '2、从 2.5.x 或更早版本直接升级的，请一并查看下方 2.6.0.0 的升级注意事项。',
    '',
    '—— 以下是 2.6.0.0 的内容 ——',
    '【升级注意事项】',
    '1、升级后第一个 10 分钟整点会关掉放了 7 天以上的线下充值单。',
    '',
    '—— 以下是 2.5.0.5 的内容 ——',
    '【问题修复】',
    '1、甲。',
    '',
    '—— 以下是 2.5.0.4 的内容 ——',
    '【问题修复】',
    '1、乙。',
    '',
    '—— 以下是 2.5.0.0、2.5.0.1 的内容，从 2.4 直接升上来的请一并看 ——',
    '【2.5.0.1 新增】',
    '- 丙',
  ].join('\n');

  it('2.5.0.3 直接升：跳过了 2.6.0.0、2.5.0.5、2.5.0.4（按说明里的先后）', () => {
    expect(skippedVersions(notes, '2.5.0.3')).toEqual([
      '2.6.0.0',
      '2.5.0.5',
      '2.5.0.4',
    ]);
  });

  it('从上一版升（2.6.0.0 → 2.6.0.1）：没有跳过的', () => {
    expect(skippedVersions(notes, '2.6.0.0')).toEqual([]);
  });

  it('一条分隔线上写了几个版本的，比当前版本新的都算；按数字比（2.5.0.10 比 2.5.0.9 新）', () => {
    expect(skippedVersions(notes, '2.4.3')).toEqual([
      '2.6.0.0',
      '2.5.0.5',
      '2.5.0.4',
      '2.5.0.0',
      '2.5.0.1',
    ]);
    expect(
      skippedVersions(
        '【优化】\n1、甲\n\n—— 以下是 2.5.0.10 的内容 ——\n乙',
        '2.5.0.9',
      ),
    ).toEqual(['2.5.0.10']);
  });

  it('没有历史、当前版本认不出来（dev）、空说明：没有跳过的', () => {
    expect(skippedVersions('【优化】\n1、甲', '2.5.0.3')).toEqual([]);
    expect(skippedVersions(notes, 'dev')).toEqual([]);
    expect(skippedVersions('', '2.5.0.3')).toEqual([]);
    expect(skippedVersions(null, '2.5.0.3')).toEqual([]);
  });
});

describe('条目里的网址拆出来做成链接', () => {
  it('只认 http(s)，网址后面的中文标点不算进去', () => {
    expect(
      linkParts(
        '先运行一键修复脚本（https://example.com/dl/fix-entrypoint.sh），否则会回到旧版',
      ),
    ).toEqual([
      { text: '先运行一键修复脚本（' },
      {
        href: 'https://example.com/dl/fix-entrypoint.sh',
        text: 'https://example.com/dl/fix-entrypoint.sh',
      },
      { text: '），否则会回到旧版' },
    ]);
    expect(linkParts('javascript:alert(1) 不是网址')).toEqual([
      { text: 'javascript:alert(1) 不是网址' },
    ]);
    expect(linkParts('')).toEqual([]);
  });
});
