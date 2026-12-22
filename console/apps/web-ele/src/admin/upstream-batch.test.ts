import type { BatchCatalog, BatchJob } from '#/api/admin-upstream-batch';

import { beforeEach, describe, expect, it } from 'vitest';

import {
  BATCH_NAME_MAX,
  buildPreviewBody,
  categoryOptions,
  categoryPlanText,
  checkState,
  clockText,
  countSelection,
  defaultSettings,
  ensureSettings,
  forgetJob,
  heldOffline,
  heldOfflineCount,
  jobCounts,
  kindMismatch,
  kindMismatchHint,
  kindNames,
  kindPlanText,
  kindSettingOf,
  manualPriceLines,
  needsManualPrice,
  normKind,
  plainWarnings,
  planRows,
  previewRemainMs,
  productListTo,
  pruneSelection,
  recallJob,
  rememberJob,
  selectionFromJob,
  settingsFromJob,
  settingsProblems,
  toggleItems,
} from './upstream-batch';
import catalogSample from './upstream-batch-samples/catalog.json';
import importSample from './upstream-batch-samples/import-job.json';
import previewSample from './upstream-batch-samples/preview-job.json';
import updatePreviewSample from './upstream-batch-samples/update-preview-job.json';

/**
 * 批量导入页面背后的算法。数据用后端测试存下来的真实出参
 * （upstream-batch-samples/，和后端报告 evidence/接口样例/ 内容一样）。
 * 样例里：四个上游分组（香港 CN2 三个商品其中一个不支持、十堰物理一个、要失败的组一个、未分组一个已导入的），
 * 两种类型（云服务器有对得上的资源类型，物理服务器没有、给了默认并标对不上）。
 */
const catalog = () => structuredClone(catalogSample.data) as BatchCatalog;
const previewJob = () => structuredClone(previewSample.data) as BatchJob;
const SUF = '1796436893156974000';
const id = (n: number) => `u${n}-${SUF}`;
const G_HK = `10${SUF}`;
const G_SY = `20${SUF}`;
const G_FAIL = `30${SUF}`;
const SOURCE = { endpoint_id: 3, plugin: 'zjmf' };

describe('勾选', () => {
  it('整组勾：只勾能导的，不支持的勾不上；再点一次整组去掉', () => {
    const c = catalog();
    const hk = c.items.filter((it) => it.group_id === G_HK);
    expect(hk).toHaveLength(3);
    const on = toggleItems(c, [], hk, true);
    expect(on).toEqual([id(1), id(2)]);
    expect(checkState(hk, new Set(on))).toBe('all');
    expect(toggleItems(c, on, hk, false)).toEqual([]);
  });

  it('全选：能导的都勾上（已导入的也勾上，按设置跳过或更新），按目录顺序、不重复', () => {
    const c = catalog();
    const all = toggleItems(c, [id(6)], c.items, true);
    expect(all).toEqual([id(1), id(2), id(3), id(5), id(6)]);
    expect(countSelection(c, all)).toEqual({ existing: 1, fresh: 4, total: 5 });
    expect(checkState(c.items, new Set(all))).toBe('all');
  });

  it('只勾了一部分是半选；一个能勾的都没有的组算没勾', () => {
    const c = catalog();
    const hk = c.items.filter((it) => it.group_id === G_HK);
    expect(checkState(hk, new Set([id(1)]))).toBe('some');
    expect(checkState(hk, new Set())).toBe('none');
    const only = c.items.filter((it) => it.id === id(4));
    expect(checkState(only, new Set([id(4)]))).toBe('none');
  });

  it('刷新目录后，上游已经没有的、变成不支持的从勾选里去掉', () => {
    const c = catalog();
    c.items = c.items.filter((it) => it.id !== id(2));
    c.items.find((it) => it.id === id(3))!.unsupported = '上游改成了通用产品';
    expect(pruneSelection(c, [id(1), id(2), id(3), id(6)])).toEqual([
      id(1),
      id(6),
    ]);
  });
});

describe('设置里摆哪些行', () => {
  it('只有要新建商品的分组、种类才出现；已导入的那一组不出现', () => {
    const c = catalog();
    const rows = planRows(c, [id(1), id(2), id(3), id(5)]);
    expect(rows.groups.map((r) => [r.group.id, r.items])).toEqual([
      [G_HK, 2],
      [G_SY, 1],
    ]);
    expect(rows.kinds.map((r) => [r.kind, r.kind_name, r.items])).toEqual([
      ['vm', '云服务器', 2],
      ['dedicated', '物理服务器', 1],
    ]);
  });

  it('把一个商品改到别的种类：那一种多出一行，名字用内置业务线的叫法', () => {
    const c = catalog();
    const rows = planRows(c, [id(1), id(2)], { [id(2)]: { kind: 'ssl' } });
    expect(rows.kinds.map((r) => [r.kind, r.kind_name, r.items])).toEqual([
      ['vm', '云服务器', 1],
      ['ssl', 'SSL 证书', 1],
    ]);
  });

  it('种类认不出的按「其他」；目录里的 kind_name 优先（管理员改过业务线的名字）', () => {
    expect(normKind('')).toBe('generic');
    expect(normKind('baremetal')).toBe('generic');
    expect(normKind('dedicated')).toBe('dedicated');
    const c = catalog();
    c.kinds[0]!.kind_name = '弹性云';
    expect(kindNames(c).vm).toBe('弹性云');
  });

  it('目录没列出来的分组照样给一行，名字按编号（和后端一样）', () => {
    const c = catalog();
    c.items.find((it) => it.id === id(6))!.group_id = '77';
    const rows = planRows(c, [id(6)]);
    expect(rows.groups.map((r) => r.group.name)).toEqual(['分组 #77']);
  });
});

describe('设置的默认值', () => {
  it('分类按目录里每组的建议；资源类型按目录的 kinds', () => {
    const c = catalog();
    const s = defaultSettings();
    ensureSettings(s, planRows(c, [id(1), id(3), id(6)]), c);
    // 后端建议：新建同名分类，挂在已有一级分类 #354 下
    expect(s.groups[G_HK]).toEqual({
      action: 'create',
      category_id: 0,
      name: `香港CN2${SUF}`,
      parent: 354,
      reason: '新建同名分类',
    });
    expect(s.groups[G_SY]!.parent).toBe(0);
    expect(s.kinds.vm).toEqual({
      action: 'existing',
      name: 'BI 上游·云服务器',
      resource_type_id: 213,
    });
    expect(s.kinds.dedicated!.resource_type_id).toBe(213);
    expect(s.markup).toEqual({
      basis: 'cost',
      rounding: 'cent',
      type: 'fixed',
      value: '0',
    });
    expect([s.status, s.on_existing, s.update_markup]).toEqual([
      2,
      'skip',
      false,
    ]);
  });

  it('运营改过的行不被默认值冲掉', () => {
    const c = catalog();
    const s = defaultSettings();
    ensureSettings(s, planRows(c, [id(1)]), c);
    s.groups[G_HK]!.name = '香港线路';
    ensureSettings(s, planRows(c, [id(1), id(3)]), c);
    expect(s.groups[G_HK]!.name).toBe('香港线路');
    expect(s.groups[G_SY]!.name).toBe(`十堰物理${SUF}`);
  });

  it('后端建议并到已有分类：默认并进去，理由留着；改成新建时默认用上游的名字和一级分组', () => {
    const c = catalog();
    const g = c.groups[0]!;
    g.category = {
      action: 'existing',
      category_id: 31,
      name: '香港',
      reason: '上次批量导入为这个上游分组建的分类',
    };
    const s = defaultSettings();
    ensureSettings(s, planRows(c, [id(1)]), c);
    expect(s.groups[G_HK]).toEqual({
      action: 'existing',
      category_id: 31,
      name: g.name,
      parent: g.parent_name,
      reason: '上次批量导入为这个上游分组建的分类',
    });
    // 上游没有一级分组的：改成新建时默认不挂
    const sy = c.groups[1]!;
    sy.category = { action: 'existing', category_id: 32, name: '十堰' };
    ensureSettings(s, planRows(c, [id(3)]), c);
    expect(s.groups[G_SY]).toMatchObject({ action: 'existing', parent: 0 });
  });

  it('目录里没有建议的种类：照后端的规则自己算（对得上的 → 第一个启用的 → 新建）', () => {
    const c = catalog();
    c.kinds = [];
    expect(kindSettingOf('vm', '云服务器', c).resource_type_id).toBe(213);
    // 没有归到 SSL 的资源类型：先放进第一个启用的
    expect(kindSettingOf('ssl', 'SSL 证书', c)).toEqual({
      action: 'existing',
      name: 'BI 上游·SSL 证书',
      resource_type_id: 213,
    });
    c.resource_types[0]!.status = 2;
    expect(kindSettingOf('ssl', 'SSL 证书', c)).toEqual({
      action: 'create',
      name: 'BI 上游·SSL 证书',
      resource_type_id: 0,
    });
  });
});

describe('资源类型对不上', () => {
  it('选的还是后端建议的那个：用后端的原话；改成新建就不算对不上', () => {
    const c = catalog();
    const s = defaultSettings();
    ensureSettings(s, planRows(c, [id(1), id(3)]), c);
    expect(kindMismatch('vm', s.kinds.vm, c)).toBe(false);
    expect(kindMismatch('dedicated', s.kinds.dedicated, c)).toBe(true);
    expect(
      kindMismatchHint('dedicated', '物理服务器', s.kinds.dedicated, c),
    ).toBe(c.kinds[1]!.hint);
    s.kinds.dedicated!.action = 'create';
    expect(kindMismatch('dedicated', s.kinds.dedicated, c)).toBe(false);
    expect(
      kindMismatchHint('dedicated', '物理服务器', s.kinds.dedicated, c),
    ).toBe('');
  });

  it('换成别的也对不上的资源类型：自己写一句同样意思的话', () => {
    const c = catalog();
    c.resource_types.push({
      code: 'x',
      id: 16,
      line_key: 'generic',
      line_kind: 'generic',
      line_name: '其他',
      name: '杂项',
      status: 1,
    });
    const hint = kindMismatchHint(
      'dedicated',
      '物理服务器',
      { action: 'existing', name: '', resource_type_id: 16 },
      c,
    );
    expect(hint).toContain('「杂项」归在「其他」业务线');
    expect(hint).toContain('要单独进「物理服务器」，改成新建资源类型');
  });
});

describe('点预览前的核对', () => {
  const ready = () => {
    const c = catalog();
    const s = defaultSettings();
    const rows = planRows(c, [id(1), id(3)]);
    ensureSettings(s, rows, c);
    return { c, rows, s };
  };

  it('默认值是能过的', () => {
    const { c, rows, s } = ready();
    expect(settingsProblems(s, rows, c)).toEqual([]);
  });

  it('并到已有分类没选分类、用已有资源类型没选：指出是哪一行', () => {
    const { c, rows, s } = ready();
    s.groups[G_HK] = { ...s.groups[G_HK]!, action: 'existing', category_id: 0 };
    s.kinds.dedicated = { action: 'existing', name: '', resource_type_id: 0 };
    expect(settingsProblems(s, rows, c)).toEqual([
      `上游分组「香港CN2${SUF}」：请选择要并到哪个已有分类`,
      '「物理服务器」类商品：请选择要用哪个资源类型',
    ]);
  });

  it('上级选了「新建一级分类」却没填名字', () => {
    const { c, rows, s } = ready();
    s.groups[G_HK]!.parent = '  ';
    expect(settingsProblems(s, rows, c)).toEqual([
      `上游分组「香港CN2${SUF}」：请填写要新建的一级分类叫什么，或者把上级改成「不挂」`,
    ]);
    s.groups[G_HK]!.parent = '云服务器';
    expect(settingsProblems(s, rows, c)).toEqual([]);
  });

  it(`名称超过 ${BATCH_NAME_MAX} 个字（中文一个字算一个）`, () => {
    const { c, rows, s } = ready();
    s.groups[G_HK]!.name = '香'.repeat(BATCH_NAME_MAX);
    expect(settingsProblems(s, rows, c)).toEqual([]);
    s.groups[G_HK]!.name = '香'.repeat(BATCH_NAME_MAX + 1);
    s.kinds.vm = {
      action: 'create',
      name: 'a'.repeat(BATCH_NAME_MAX + 1),
      resource_type_id: 0,
    };
    expect(settingsProblems(s, rows, c)).toEqual([
      `上游分组「香港CN2${SUF}」：分类名称超过 128 个字`,
      '「云服务器」类商品：资源类型名称超过 128 个字',
    ]);
  });

  it('加价：不是数字不行；按成本价不能为负，按上游标准价可以为负（折扣）', () => {
    const { c, rows, s } = ready();
    s.markup.value = 'abc';
    expect(settingsProblems(s, rows, c)).toEqual(['加价数值不是数字']);
    s.markup.value = '';
    expect(settingsProblems(s, rows, c)).toEqual(['加价数值不是数字']);
    s.markup.value = '-10';
    expect(settingsProblems(s, rows, c)).toEqual(['加价数值须为非负数']);
    s.markup.basis = 'standard';
    expect(settingsProblems(s, rows, c)).toEqual([]);
  });
});

describe('预览的入参（后端 BatchImportReq）', () => {
  it('接入点、勾选、每一行分类和资源类型、加价、状态都带上', () => {
    const c = catalog();
    const selected = [id(1), id(2), id(3), id(5)];
    const s = defaultSettings();
    ensureSettings(s, planRows(c, selected), c);
    s.groups[G_SY] = {
      action: 'existing',
      category_id: 31,
      name: '',
      parent: 0,
      reason: '',
    };
    s.kinds.dedicated = {
      action: 'create',
      name: ' 魔方 V10·物理服务器 ',
      resource_type_id: 0,
    };
    s.markup = {
      basis: 'cost',
      rounding: 'cent',
      type: 'percent',
      value: ' 20 ',
    };
    expect(buildPreviewBody(SOURCE, c, selected, {}, s)).toEqual({
      endpoint_id: 3,
      groups: {
        [G_HK]: {
          action: 'create',
          name: `香港CN2${SUF}`,
          parent_id: 354,
          parent_name: '',
        },
        [G_SY]: { action: 'existing', category_id: 31 },
      },
      items: [{ id: id(1) }, { id: id(2) }, { id: id(3) }, { id: id(5) }],
      markup: { basis: 'cost', rounding: 'cent', type: 'percent', value: '20' },
      on_existing: 'skip',
      plugin: '',
      resource_types: {
        dedicated: { action: 'create', name: '魔方 V10·物理服务器' },
        vm: { action: 'existing', resource_type_id: 213 },
      },
      status: 2,
      update_markup: false,
    });
  });

  it('上级是按名字新建的一级分类：parent_id 为 0，带 parent_name', () => {
    const c = catalog();
    const s = defaultSettings();
    ensureSettings(s, planRows(c, [id(1)]), c);
    s.groups[G_HK]!.parent = ' 云服务器 ';
    expect(buildPreviewBody(SOURCE, c, [id(1)], {}, s).groups[G_HK]).toEqual({
      action: 'create',
      name: `香港CN2${SUF}`,
      parent_id: 0,
      parent_name: '云服务器',
    });
  });

  it('全局配置（接入点 id 为 0）带插件名', () => {
    const c = catalog();
    const body = buildPreviewBody(
      { endpoint_id: 0, plugin: 'mofang_finance' },
      c,
      [id(1)],
      {},
      defaultSettings(),
    );
    expect([body.endpoint_id, body.plugin]).toEqual([0, 'mofang_finance']);
  });

  it('改名、改种类：只有和上游不一样时才带', () => {
    const c = catalog();
    const body = buildPreviewBody(
      SOURCE,
      c,
      [id(1), id(2), id(3)],
      {
        [id(1)]: { kind: 'vm', name: '香港 A' },
        [id(2)]: { name: ' 香港 B ' },
        [id(3)]: { kind: 'generic' },
      },
      defaultSettings(),
    );
    expect(body.items).toEqual([
      { id: id(1) },
      { id: id(2), name: '香港 B' },
      { id: id(3), kind: 'generic' },
    ]);
  });

  it('已导入的怎么办：勾了已导入的才带 update；「加价规则也换」只在 update 时有效', () => {
    const c = catalog();
    const s = defaultSettings();
    s.on_existing = 'update';
    s.update_markup = true;
    const withOld = buildPreviewBody(SOURCE, c, [id(1), id(5)], {}, s);
    expect([withOld.on_existing, withOld.update_markup]).toEqual([
      'update',
      true,
    ]);
    const noOld = buildPreviewBody(SOURCE, c, [id(1)], {}, s);
    expect([noOld.on_existing, noOld.update_markup]).toEqual(['skip', false]);
    s.on_existing = 'skip';
    expect(buildPreviewBody(SOURCE, c, [id(5)], {}, s).update_markup).toBe(
      false,
    );
  });

  it('不支持的商品不会进入参（就算勾选里混进来了）', () => {
    const c = catalog();
    const body = buildPreviewBody(
      SOURCE,
      c,
      [id(4), id(6)],
      {},
      defaultSettings(),
    );
    expect(body.items).toEqual([{ id: id(6) }]);
  });
});

describe('任务', () => {
  it('预览各种结果的个数；要动手的 = 新建 + 更新', () => {
    expect(jobCounts(previewJob())).toMatchObject({
      categoriesToCreate: 3,
      create: 3,
      failed: 1,
      pending: 0,
      resourceTypesToCreate: 1,
      skip: 1,
      todo: 3,
      unsupported: 1,
      update: 0,
    });
    expect(
      jobCounts(structuredClone(updatePreviewSample.data) as BatchJob),
    ).toMatchObject({ create: 0, todo: 1, update: 1 });
    expect(
      jobCounts(structuredClone(importSample.data) as BatchJob),
    ).toMatchObject({ created: 2, failed: 1, skipped: 3, updated: 0 });
  });

  it('要手填价格：认后端的 needs_manual_price，明细是 manual_prices（规格、原因、缺哪些周期；空 = 所有周期）', () => {
    const items = previewJob().items;
    // 样例：十堰 E5（上游 u3）带付费镜像，所有周期都缺镜像的价
    const sy = items.find((it) => it.upstream_id === `u3-${SUF}`)!;
    expect(sy.needs_manual_price).toBe(true);
    expect(needsManualPrice(sy)).toBe(true);
    expect(manualPriceLines(sy)).toEqual([
      {
        cycles: '所有周期',
        reason: '上游有付费镜像（Windows 2019）',
        spec: '镜像（image_id）',
      },
    ]);
    // 只缺几个周期：后端给了周期名用它的；只有周期编码时按本地周期的叫法
    sy.manual_prices = [
      {
        cycle_names: ['月付', '年付'],
        cycles: [1, 4],
        reason: '上游没给这几个周期的价',
        spec_code: 'bw',
        spec_name: '带宽',
      },
      {
        cycles: [2, 3],
        reason: '上游没给这几个周期的价',
        spec_code: 'disk',
        spec_name: '',
      },
    ];
    expect(manualPriceLines(sy)).toEqual([
      {
        cycles: '月付、年付',
        reason: '上游没给这几个周期的价',
        spec: '带宽（bw）',
      },
      {
        cycles: '季付、半年付',
        reason: '上游没给这几个周期的价',
        spec: 'disk',
      },
    ]);
    const hk = items.find((it) => it.upstream_id === `u1-${SUF}`)!;
    expect(needsManualPrice(hk)).toBe(false);
    expect(manualPriceLines(hk)).toEqual([]);
  });

  it('后端给了 needs_manual_price 就只认它，不再按提示里的「手填」认；提示照常全列', () => {
    const item = {
      needs_manual_price: false,
      warnings: [
        '上游周期「两年」本地没有对应的计费周期，已跳过',
        '上游有付费镜像（Windows 2019），镜像加价需手填',
      ],
    };
    expect(needsManualPrice(item)).toBe(false);
    expect(manualPriceLines(item)).toEqual([]);
    expect(plainWarnings(item)).toEqual(item.warnings);
    // 样例里十堰 E5 的提示里也有「需手填」那一句：照常列，明细另外标红
    const sy = previewJob().items.find((it) => it.upstream_id === `u3-${SUF}`)!;
    expect(plainWarnings(sy)).toEqual(sy.warnings);
  });

  it('老后端（没有 needs_manual_price 这个键）兜底：提示里写着「手填」的那几句当要手填', () => {
    const item = {
      warnings: [
        '上游周期「两年」本地没有对应的计费周期，已跳过',
        '「镜像」的档位不是数值，无法自动按档定价，请在计价页手填',
      ],
    };
    expect(needsManualPrice(item)).toBe(true);
    expect(manualPriceLines(item)).toEqual([
      {
        cycles: '',
        reason: '「镜像」的档位不是数值，无法自动按档定价，请在计价页手填',
        spec: '',
      },
    ]);
    // 标红的那句不再在普通提示里重复
    expect(plainWarnings(item)).toEqual([
      '上游周期「两年」本地没有对应的计费周期，已跳过',
    ]);
    expect(needsManualPrice({ warnings: [] })).toBe(false);
  });

  it('预览的有效期：跑完才有，过期是 0 或负数', () => {
    const job = previewJob();
    const until = Date.parse(job.valid_until!);
    expect(previewRemainMs(job, until - 90_000)).toBe(90_000);
    expect(previewRemainMs(job, until + 1)).toBeLessThan(0);
    expect(previewRemainMs({ ...job, status: 'running' }, until)).toBeNull();
    expect(
      previewRemainMs({ ...job, valid_until: undefined }, until),
    ).toBeNull();
    expect(clockText(90_000)).toBe('01:30');
    expect(clockText(29 * 60_000 + 59_999)).toBe('29:59');
    expect(clockText(-5)).toBe('00:00');
  });

  it('从预览任务还原勾选：不支持的、目录里没有的不还原；改过的名字认得出', () => {
    const c = catalog();
    const job = previewJob();
    // 样例里十堰物理机预览时改名成了「十堰 E5」
    const { overrides, selected } = selectionFromJob(job, c);
    expect(selected).toEqual([id(1), id(2), id(3), id(5), id(6)]);
    expect(overrides).toEqual({ [id(3)]: { name: '十堰 E5' } });
    job.items[0]!.kind = 'dedicated';
    job.items.push({ ...job.items[0]!, upstream_id: 'gone' });
    expect(selectionFromJob(job, c).overrides[id(1)]).toEqual({
      kind: 'dedicated',
    });
  });

  it('从预览任务还原设置：加价、状态、每组的分类、每种的资源类型', () => {
    const c = catalog();
    const s = settingsFromJob(previewJob(), c);
    expect(s.markup).toEqual({
      basis: 'cost',
      rounding: 'cent',
      type: 'percent',
      value: '50',
    });
    expect([s.status, s.on_existing, s.update_markup]).toEqual([
      2,
      'skip',
      false,
    ]);
    expect(s.groups[G_HK]).toMatchObject({ action: 'create', parent: 354 });
    expect(s.groups[G_FAIL]).toMatchObject({ action: 'create', parent: 0 });
    expect(s.kinds.vm).toMatchObject({
      action: 'existing',
      resource_type_id: 213,
    });
    // 样例里物理服务器预览时改成了新建
    expect(s.kinds.dedicated).toEqual({
      action: 'create',
      name: 'BI 上游·物理服务器',
      resource_type_id: 0,
    });
    // 还原出来的设置再拼一次入参，和当时的安排一样
    const { overrides, selected } = selectionFromJob(previewJob(), c);
    const body = buildPreviewBody(SOURCE, c, selected, overrides, s);
    expect(body.resource_types).toEqual({
      dedicated: { action: 'create', name: 'BI 上游·物理服务器' },
      vm: { action: 'existing', resource_type_id: 213 },
    });
    expect(Object.keys(body.groups)).toEqual([G_HK, G_SY, G_FAIL]);
  });
});

describe('写成一句话', () => {
  const cats = categoryOptions([
    {
      children: [{ id: 27, name: '香港', parent_id: 26 }],
      id: 26,
      name: '云服务器',
      parent_id: 0,
    },
  ]);

  it('分类下拉：一级在前，二级写成「父 / 子」', () => {
    expect(cats).toEqual([
      { id: 26, path: '云服务器', top: true },
      { id: 27, path: '云服务器 / 香港', top: false },
    ]);
  });

  it('分类安排', () => {
    expect(
      categoryPlanText(
        { action: 'existing', category_id: 27, name: '香港' },
        cats,
      ),
    ).toBe('并到已有分类「云服务器 / 香港」');
    expect(
      categoryPlanText(
        { action: 'create', name: '香港 CN2', parent_id: 26 },
        cats,
      ),
    ).toBe('新建分类「香港 CN2」，挂在「云服务器」下');
    expect(
      categoryPlanText(
        { action: 'create', name: '香港 CN2', parent_id: 99 },
        cats,
      ),
    ).toBe('新建分类「香港 CN2」，挂在「#99」下');
    expect(
      categoryPlanText({
        action: 'create',
        name: '香港 CN2',
        parent_name: '云服务器',
      }),
    ).toBe(
      '新建分类「香港 CN2」，上级是一级分类「云服务器」（有同名的就用它，没有就新建）',
    );
    expect(categoryPlanText({ action: 'create', name: '十堰物理' })).toBe(
      '新建一级分类「十堰物理」',
    );
  });

  it('资源类型安排', () => {
    const [vm, bm] = previewJob().kinds;
    expect(kindPlanText(vm!)).toBe(
      '用已有资源类型「BI 云服务器」（业务线：云服务器）',
    );
    expect(kindPlanText(bm!)).toBe(
      '新建资源类型「BI 上游·物理服务器」，归到「物理服务器」业务线',
    );
  });

  it('去商品列表的地址：带分类、带名字', () => {
    expect(productListTo()).toEqual({ path: '/catalog/products', query: {} });
    expect(productListTo(27)).toEqual({
      path: '/catalog/products',
      query: { category_id: '27' },
    });
    expect(productListTo(27, '香港 A')).toEqual({
      path: '/catalog/products',
      query: { category_id: '27', name: '香港 A' },
    });
  });
});

describe('记住最近的任务', () => {
  beforeEach(() => forgetJob());

  it('记下、取回；过了 4 个半小时的不再取（后端早就清了）', () => {
    expect(recallJob()).toBeNull();
    const job = previewJob();
    rememberJob(job, 1_000_000);
    expect(recallJob(1_000_000 + 60_000)).toEqual({
      at: 1_000_000,
      id: job.id,
      source: 'BI 上游 · 全局配置',
      type: 'preview',
    });
    expect(recallJob(1_000_000 + 4.5 * 3600 * 1000 + 1)).toBeNull();
    expect(recallJob(1_000_000 + 60_000)).toBeNull();
  });

  it('存的东西坏了当没有', () => {
    localStorage.setItem('smart_admin_upstream_batch_job', '{oops');
    expect(recallJob()).toBeNull();
    localStorage.setItem('smart_admin_upstream_batch_job', '{"id":""}');
    expect(recallJob()).toBeNull();
  });
});

describe('设置是上架、但要先填价格的：先按下架建（2.6.3.1 product-3）', () => {
  it('只认 held_offline === true；老后端没有这个键、给的不是 true 都当 false', () => {
    expect(heldOffline({ held_offline: true })).toBe(true);
    for (const v of [false, undefined, 'true', 1])
      expect([v, heldOffline({ held_offline: v as any })]).toEqual([v, false]);
  });

  it('导入结果里几个：认汇总的 summary.held_offline；汇总里没有时数新建成功里 held_offline 的', () => {
    const job = structuredClone(importSample.data) as BatchJob;
    expect(heldOfflineCount(job)).toBe(0);
    job.items.find((it) => it.name === '十堰 E5')!.held_offline = true;
    expect(heldOfflineCount(job)).toBe(1);
    // 失败的、跳过的不算（没建出来）
    job.items.find((it) => it.name === '导入时失败')!.held_offline = true;
    expect(heldOfflineCount(job)).toBe(1);
    job.summary = { ...job.summary, held_offline: 2 };
    expect(heldOfflineCount(job)).toBe(2);
  });
});
