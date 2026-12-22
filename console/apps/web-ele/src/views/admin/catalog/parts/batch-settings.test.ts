import type { BatchSettings, ItemOverrides } from '#/admin/upstream-batch';
import type {
  BatchCatalog,
  BatchLocalCategory,
} from '#/api/admin-upstream-batch';

import { h, reactive } from 'vue';

import { beforeEach, describe, expect, it, vi } from 'vitest';

import { defaultSettings } from '#/admin/upstream-batch';
import catalogSample from '#/admin/upstream-batch-samples/catalog.json';

import { button, click, fill, mount, text, tick } from './batch-test-kit';

/**
 * 批量导入第三步：设置。组件用真的，目录是后端的真实出参（upstream-batch-samples/catalog.json）：
 * 香港 CN2 那组后端建议「新建同名分类，挂在一级分类 #354 下」，别的组建议新建成一级分类；
 * 云服务器有对得上的资源类型（#213 BI 云服务器），物理服务器没有、后端先给了 #213 并标对不上。
 */
vi.mock('#/admin/kit', async () => {
  const { h: hh } = await import('vue');
  const Box = (p: any, { slots }: any) =>
    hh('div', [p.header ?? slots.header?.(), slots.default?.()]);
  return {
    KitCard: Box,
    t: (s: string, p?: Record<string, any>) =>
      s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? '')),
  };
});

const { default: BatchSettingsPart } = await import('./batch-settings.vue');

const SUF = '1796436893156974000';
const id = (n: number) => `u${n}-${SUF}`;
const G_HK = `10${SUF}`;
const G_SY = `20${SUF}`;
const sample = () => structuredClone(catalogSample.data) as BatchCatalog;
const CATS: BatchLocalCategory[] = [
  {
    children: [{ id: 31, name: '香港', parent_id: 354 }],
    id: 354,
    name: '云服务器',
    parent_id: 0,
  },
  { id: 40, name: '物理机', parent_id: 0 },
];

async function open(
  selected: string[],
  extra: Record<string, any> = {},
  catalog = sample(),
) {
  const state = reactive({
    back: 0,
    overrides: {} as ItemOverrides,
    preview: 0,
    resume: 0,
    settings: defaultSettings() as BatchSettings,
  });
  if (extra.overrides) state.overrides = extra.overrides;
  const m = mount(() =>
    h(BatchSettingsPart as any, {
      canPreview: true,
      catalog,
      categories: CATS,
      ...extra,
      onBack: () => state.back++,
      onPreview: () => state.preview++,
      onResume: () => state.resume++,
      overrides: state.overrides,
      selected,
      settings: state.settings,
    }),
  );
  await tick();
  return { ...m, state };
}
const groupRow = (el: HTMLElement, gid: string) =>
  el.querySelector(`[data-group="${gid}"]`) as HTMLElement;
const kindRow = (el: HTMLElement, kind: string) =>
  el.querySelector(`[data-kind="${kind}"]`) as HTMLElement;
/** 点一个单选项（按它旁边的字找） */
async function choose(root: ParentNode, label: string) {
  const radio = [...root.querySelectorAll('label.el-radio')].find(
    (l) => (l.textContent || '').trim() === label,
  );
  if (!radio) throw new Error(`没找到单选项：${label}`);
  (radio.querySelector('input') as HTMLInputElement).click();
  await tick();
}
const checkedRadio = (root: ParentNode) =>
  (root.querySelector('label.el-radio.is-checked')?.textContent || '').trim();

beforeEach(() => {
  document.body.innerHTML = '';
});

describe('批量导入 · 设置', () => {
  it('只摆有要新建商品的分组和类型；默认值用后端的建议', async () => {
    const p = await open([id(1), id(2), id(3), id(5)]);
    expect(text(p.el)).toContain(
      '这次勾了 4 个商品：要新建 3 个，已导入过 1 个',
    );
    expect(p.el.querySelectorAll('[data-group]')).toHaveLength(2);
    expect(p.el.querySelectorAll('[data-kind]')).toHaveLength(2);

    const hk = groupRow(p.el, G_HK);
    expect(text(hk)).toContain(`云服务器BI${SUF} / 香港CN2${SUF}`);
    expect(text(hk)).toContain('2 个要新建的商品');
    expect(checkedRadio(hk)).toBe('新建分类');
    expect((hk.querySelector('input.el-input__inner') as any).value).toBe(
      `香港CN2${SUF}`,
    );
    // 上级是后端建议的已有一级分类 #354，下拉里显示它的名字
    expect(text(hk)).toContain('云服务器');
    expect(text(hk)).toContain('默认这样放是因为：新建同名分类');
    expect(p.state.settings.groups[G_HK]).toMatchObject({
      action: 'create',
      parent: 354,
    });
    expect(p.state.settings.groups[G_SY]).toMatchObject({
      action: 'create',
      parent: 0,
    });

    const vm = kindRow(p.el, 'vm');
    expect(checkedRadio(vm)).toBe('用已有资源类型');
    expect(text(vm)).toContain('BI 云服务器（业务线：云服务器）');
    expect(text(vm)).not.toContain('业务线对不上');
    expect(p.state.settings.kinds.vm).toMatchObject({
      action: 'existing',
      resource_type_id: 213,
    });
    p.unmount();
  });

  it('资源类型对不上：醒目提示用后端的原话；一键改成新建，名字默认「插件名·业务线名」', async () => {
    const p = await open([id(1), id(3)]);
    const bm = kindRow(p.el, 'dedicated');
    expect(text(bm)).toContain('业务线对不上');
    expect(text(bm)).toContain(
      '这个渠道没有归到「物理服务器」的资源类型，先放进「BI 云服务器」（在「云服务器」业务线）；要单独进「物理服务器」，改成新建资源类型',
    );
    expect(bm.querySelector('.el-alert--warning')).not.toBeNull();
    await click('改成新建资源类型', bm);
    // 原来选的资源类型留着（改回「用已有」时还在），拼入参时新建的不带它
    expect(p.state.settings.kinds.dedicated).toEqual({
      action: 'create',
      name: 'BI 上游·物理服务器',
      resource_type_id: 213,
    });
    expect(text(bm)).not.toContain('业务线对不上');
    expect(text(bm)).toContain('会自动归到「物理服务器」业务线');
    p.unmount();
  });

  it('改成并到已有分类：没选分类点预览会指出来，不往下走；选了才走', async () => {
    const p = await open([id(3)]);
    const sy = groupRow(p.el, G_SY);
    await choose(sy, '并到已有分类');
    expect(p.state.settings.groups[G_SY]!.action).toBe('existing');
    await click('开始预览');
    expect(p.state.preview).toBe(0);
    expect(text(p.el)).toContain('还有地方没填对');
    expect(text(p.el)).toContain(
      `上游分组「十堰物理${SUF}」：请选择要并到哪个已有分类`,
    );
    p.state.settings.groups[G_SY]!.category_id = 40;
    await tick();
    // 改了设置，上次核出来的问题收起来
    expect(text(p.el)).not.toContain('还有地方没填对');
    expect(text(sy)).toContain('物理机');
    await click('开始预览');
    expect(p.state.preview).toBe(1);
    p.unmount();
  });

  it('上级选「新建一级分类」：多出一个填名字的框，默认是上游一级分组的名字；清空了点预览会指出来', async () => {
    const p = await open([id(1)]);
    const hk = groupRow(p.el, G_HK);
    expect(text(hk)).not.toContain('一级分类叫');
    p.state.settings.groups[G_HK]!.parent = `云服务器BI${SUF}`;
    await tick();
    expect(text(hk)).toContain('一级分类叫');
    expect(text(hk)).toContain('本站已有同名的一级分类就用它，没有才新建');
    const input = [...hk.querySelectorAll('input.el-input__inner')].at(
      -1,
    ) as HTMLInputElement;
    expect(input.value).toBe(`云服务器BI${SUF}`);
    await fill(input, '');
    expect(p.state.settings.groups[G_HK]!.parent).toBe('');
    await click('开始预览');
    expect(p.state.preview).toBe(0);
    expect(text(p.el)).toContain(
      '请填写要新建的一级分类叫什么，或者把上级改成「不挂」',
    );
    p.unmount();
  });

  it('加价规则：默认固定加价 0；按成本价不能为负；按上游标准价可以为负并多一句说明', async () => {
    const p = await open([id(1)]);
    expect(p.state.settings.markup).toEqual({
      basis: 'cost',
      rounding: 'cent',
      type: 'fixed',
      value: '0',
    });
    expect(text(p.el)).toContain('本位币');
    p.state.settings.markup.value = '-10';
    await tick();
    await click('开始预览');
    expect(p.state.preview).toBe(0);
    expect(text(p.el)).toContain('加价数值须为非负数');
    p.state.settings.markup.basis = 'standard';
    await tick();
    expect(text(p.el)).toContain('如 -10 表示按标准价九折卖');
    await click('开始预览');
    expect(p.state.preview).toBe(1);
    p.unmount();
  });

  it('固定加价的单位是本位币，比例加价是 %', async () => {
    const p = await open([id(1)], { baseCurrency: 'CNY' });
    const unit = () => text(p.el.querySelector('.el-input-group__append')!);
    expect(unit().trim()).toBe('CNY');
    p.state.settings.markup.type = 'percent';
    await tick();
    expect(unit().trim()).toBe('%');
    p.unmount();
  });

  it('导入后状态默认下架；选上架给醒目提醒', async () => {
    const p = await open([id(1)]);
    expect(p.state.settings.status).toBe(2);
    const box = p.el.querySelector('.ubt-status') as HTMLElement;
    expect(checkedRadio(box)).toBe('下架');
    expect(text(p.el)).toContain('建议先下架，看过价格再上架');
    expect(text(p.el)).not.toContain('选了直接上架');
    await choose(box, '上架');
    expect(p.state.settings.status).toBe(1);
    expect(text(p.el)).toContain('选了直接上架：导入后客户马上就能买');
    // 2.6.3.1 product-3 起要手填价格的新商品先按下架建，不再说「等于白送」
    expect(text(p.el)).toContain(
      '有规格要手填价格的商品会先建为「下架」，填好价格再上架',
    );
    expect(text(p.el)).not.toContain('等于白送');
    p.unmount();
  });

  it('已导入的商品：没勾已导入的不用选；勾了默认跳过，选更新才出「加价规则也换成这次的」', async () => {
    const a = await open([id(1)]);
    expect(text(a.el)).toContain('这次勾的商品都没导入过。');
    expect(a.el.querySelector('.ubt-existing')).toBeNull();
    a.unmount();

    const p = await open([id(1), id(5)]);
    expect(text(p.el)).toContain('勾的商品里有 1 个已经导入过');
    const box = p.el.querySelector('.ubt-existing') as HTMLElement;
    expect(checkedRadio(box)).toBe('跳过，不动它们');
    expect(text(p.el)).not.toContain('加价规则也换成这次的');
    await choose(box, '更新价格和规格');
    expect(p.state.settings.on_existing).toBe('update');
    expect(text(p.el)).toContain('加价规则也换成这次的');
    expect(text(p.el)).toContain('自定价的商品只同步规格');
    // 后端（cr-1210 product-2）：自定价商品遇到上游新增了带价的档位，这一个不更新，结果里写原因
    expect(text(p.el)).toContain(
      '上游新增了带价的档位时，这个商品这次不更新（结果里写明原因，要单独「从上游同步规格」）',
    );
    (p.el.querySelector('.ubt-update input') as HTMLInputElement).click();
    await tick();
    expect(p.state.settings.update_markup).toBe(true);
    p.unmount();
  });

  it('勾的全是已导入的：没有要选的分类和资源类型', async () => {
    const p = await open([id(5)]);
    expect(text(p.el)).toContain('这次没有要新建的商品，不用选分类。');
    expect(text(p.el)).toContain('这次没有要新建的商品，不用选资源类型。');
    expect(p.el.querySelectorAll('[data-group], [data-kind]')).toHaveLength(0);
    p.unmount();
  });

  it('把商品改到别的类型：那种类型多一行，默认值照后端的规则算', async () => {
    const p = await open([id(1), id(2)], {
      overrides: { [id(2)]: { kind: 'ssl' } },
    });
    const ssl = kindRow(p.el, 'ssl');
    expect(text(ssl)).toContain('SSL 证书');
    expect(text(ssl)).toContain('1 个要新建的商品');
    // 这个上游没有归到 SSL 的资源类型：先放进第一个启用的，标对不上
    expect(p.state.settings.kinds.ssl).toMatchObject({
      action: 'existing',
      resource_type_id: 213,
    });
    expect(text(ssl)).toContain('业务线对不上');
    expect(text(ssl)).toContain('「BI 云服务器」归在「云服务器」业务线');
    p.unmount();
  });

  it('后端不收这次预览：原话显示在按钮上面', async () => {
    const p = await open([id(1)], {
      error:
        '上游目录里找不到这些商品：u1（可能已下架或目录有变），请刷新目录后再选',
    });
    expect(text(p.el)).toContain('预览没有开始');
    expect(text(p.el)).toContain(
      '上游目录里找不到这些商品：u1（可能已下架或目录有变），请刷新目录后再选',
    );
    p.unmount();
  });

  it('没有预览的权限点：按钮点不了并写明；上一步照常', async () => {
    const p = await open([id(1)], { canPreview: false });
    expect(button('开始预览')).toBeUndefined();
    expect(text(p.el)).toContain('没有「商品-批量导入预览」的权限');
    await click('上一步');
    expect(p.state.back).toBe(1);
    p.unmount();
  });

  it('勾选和设置没变、刚才的预览还能用：给「回到刚才的预览」，也可以重新预览', async () => {
    const p = await open([id(1)], { resumable: true });
    await click('回到刚才的预览');
    expect(p.state.resume).toBe(1);
    await click('重新预览');
    expect(p.state.preview).toBe(1);
    expect(button('开始预览')).toBeUndefined();
    p.unmount();
  });

  it('分类列表取不到：提示原因；后端建议并进去的那个分类照样认得出', async () => {
    const c = sample();
    c.groups[1]!.category = {
      action: 'existing',
      category_id: 77,
      name: '十堰机房',
      reason: '上次批量导入为这个上游分组建的分类',
    };
    const p = await open(
      [id(3)],
      {
        categories: [],
        categoriesError: '没有权限',
      },
      c,
    );
    expect(text(p.el)).toContain('读不到本站的分类列表（没有权限）');
    const sy = groupRow(p.el, G_SY);
    expect(checkedRadio(sy)).toBe('并到已有分类');
    expect(text(sy)).toContain('十堰机房');
    expect(text(sy)).toContain(
      '默认这样放是因为：上次批量导入为这个上游分组建的分类',
    );
    await click('开始预览');
    expect(p.state.preview).toBe(1);
    p.unmount();
  });
});
