import type { BatchJob } from '#/api/admin-upstream-batch';

import { h, reactive } from 'vue';

import { beforeEach, describe, expect, it, vi } from 'vitest';

import importSample from '#/admin/upstream-batch-samples/import-job.json';
import updateImportSample from '#/admin/upstream-batch-samples/update-import-job.json';

import { button, click, mount, rowOf, text, tick } from './batch-test-kit';

/**
 * 批量导入第五步：导入和结果。组件用真的，任务是后端测试存下来的真实出参（upstream-batch-samples/import-job.json）：
 * 香港 A、十堰 E5 新建成功（商品 #229、#230，进了新建的分类 #355、#356），「导入时失败」失败（上游币种没有汇率），
 * 香港 B（预览时没通过）、通用产品（上游不支持）、早就导过的（已导入）三个跳过；
 * 新建了 2 个分类、1 个资源类型，为「要失败的组」建的分类没用上、已删掉。
 */
vi.mock('#/admin/kit', async () => {
  const { h: hh } = await import('vue');
  const Box = (p: any, { slots }: any) =>
    hh('div', [p.header ?? slots.header?.(), slots.default?.()]);
  /** 弹窗：开着才画，标题、正文和底部按钮都画出来 */
  const Modal = (p: any, { slots }: any) =>
    p.modelValue
      ? hh('div', { class: 'modal', 'data-title': p.title }, [
          hh('h3', p.title),
          slots.default?.(),
          slots.footer?.(),
        ])
      : null;
  Modal.props = ['modelValue', 'title', 'width'];
  return {
    KitCard: Box,
    KitModal: Modal,
    t: (s: string, p?: Record<string, any>) =>
      s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? '')),
  };
});

const { default: BatchResultPart } = await import('./batch-result.vue');

const SUF = '1796436893156974000';
const doneJob = () => structuredClone(importSample.data) as BatchJob;
/** 还在导：前两个处理完了，后面四个没轮到 */
function runningJob(): BatchJob {
  const job = doneJob();
  job.status = 'running';
  job.done = 2;
  delete job.finished_at;
  delete job.created_categories;
  delete job.created_resource_types;
  delete job.removed_empty;
  job.items = job.items.map((it, i) =>
    i < 2 ? it : { ...it, action: 'pending', reason: '' },
  );
  job.summary = { created: 1, pending: 4, skipped: 1 };
  return job;
}

async function open(job: BatchJob, extra: Record<string, any> = {}) {
  const state = reactive({
    events: [] as Array<[string, unknown?]>,
    job,
  });
  const m = mount(() =>
    h(BatchResultPart as any, {
      ...extra,
      job: state.job,
      onAgain: () => state.events.push(['again']),
      onProducts: (id?: number) => state.events.push(['products', id]),
      onRetry: () => state.events.push(['retry']),
    }),
  );
  await tick();
  return { ...m, state };
}
const links = (root: ParentNode) =>
  [...root.querySelectorAll('a')].map((a) => [
    text(a).trim(),
    (a as HTMLElement).dataset.to,
    a.getAttribute('target'),
  ]);
const listTo = (categoryId: number, name?: string) =>
  JSON.stringify({
    path: '/catalog/products',
    query: { category_id: String(categoryId), ...(name ? { name } : {}) },
  });

beforeEach(() => {
  document.body.innerHTML = '';
});

describe('批量导入 · 导入结果', () => {
  it('导的时候：进度条和「已处理几个」，没轮到的写排队中；按钮先不让点', async () => {
    const p = await open(runningJob());
    expect(text(p.el)).toContain('导入中');
    expect(text(p.el)).toContain('已处理 2 / 6 个商品');
    expect(text(p.el)).toContain('33%');
    expect(text(rowOf('香港 A', p.el)!)).toContain('新建成功');
    expect(text(rowOf('十堰 E5', p.el)!)).toContain('排队中');
    expect(p.el.querySelector('.ubr-summary')).toBeNull();
    expect(button('去商品列表', p.el)).toBeUndefined();
    expect(button('再导一批', p.el)).toBeUndefined();
    p.unmount();
  });

  it('导完：新建 / 更新 / 跳过 / 失败各几个；新建了哪些分类（点开是商品列表筛到它）、资源类型，哪些没用上删掉了', async () => {
    const p = await open(doneJob());
    expect(text(p.el)).toContain('导入完成');
    const sum = text(p.el.querySelector('.ubr-summary')!);
    expect(sum).toContain('新建 2');
    expect(sum).toContain('更新 0');
    expect(sum).toContain('跳过 3');
    expect(sum).toContain('失败 1');
    expect(text(p.el)).toContain(
      '新建的商品现在是「下架」，客户看不到。点进去看过价格、规格和描述，再到商品列表里上架。',
    );
    const made = p.el.querySelector('.ubr-made') as HTMLElement;
    expect(links(made)).toEqual([
      [`香港CN2${SUF}`, listTo(355), '_blank'],
      [`十堰物理${SUF}`, listTo(356), '_blank'],
    ]);
    expect(text(made)).toContain('这次新建的资源类型');
    expect(text(made)).toContain('BI 上游·物理服务器');
    expect(text(made)).toContain('没用上，已经删掉');
    expect(text(made)).toContain(`分类「要失败的组${SUF}」`);
    p.unmount();
  });

  it('新建成功的能点进去看：商品列表里的那个商品、它的计价页和规格页', async () => {
    const p = await open(doneJob());
    const row = rowOf('香港 A', p.el)!;
    expect(text(row)).toContain('新建成功');
    expect(links(row)).toEqual([
      ['#229 香港 A', listTo(355, '香港 A'), '_blank'],
      ['计价', '/catalog/products/229/pricing', '_blank'],
      ['规格', '/catalog/products/229/specs', '_blank'],
    ]);
    expect(text(row)).toContain('规格 5 项');
    expect(text(row)).toContain(
      '上游周期「两年」本地没有对应的计费周期，已跳过',
    );
    expect(links(rowOf('十堰 E5', p.el)!)[0]).toEqual([
      '#230 十堰 E5',
      listTo(356, '十堰 E5'),
      '_blank',
    ]);
    p.unmount();
  });

  it('跳过、失败：后端的原话写在行里；失败的标红，没有本地商品', async () => {
    const p = await open(doneJob());
    const failed = rowOf('导入时失败', p.el)!;
    expect(text(failed)).toContain('失败');
    expect(text(failed)).toContain(
      '上游按 ZZZ 标价，本站本位币是 CNY，但 ZZZ 没有可用汇率：请先在「币种与汇率」启用 ZZZ 并录入汇率（currency: 币种未启用）',
    );
    expect(failed.querySelector('.ubr-reason.is-bad')).not.toBeNull();
    expect(links(failed)).toEqual([]);

    expect(text(rowOf('香港 B', p.el)!)).toContain(
      '预览时没通过：上游报价没有拿全（年付 2 核算价超时）',
    );
    expect(text(rowOf('通用产品', p.el)!)).toContain(
      '上游不支持：通用产品不支持',
    );
    const old = rowOf('早就导过的', p.el)!;
    expect(text(old)).toContain('跳过');
    expect(text(old)).toContain('已导入过（商品 #228「老商品」），按设置跳过');
    expect(links(old)).toEqual([
      ['#228 老商品', listTo(354, '老商品'), '_blank'],
    ]);
    p.unmount();
  });

  it('更新已导入的：逐个本地商品写成功还是失败（失败的原话标红）', async () => {
    const job = structuredClone(updateImportSample.data) as BatchJob;
    const p = await open(job);
    expect(text(p.el.querySelector('.ubr-summary')!)).toContain('更新 1');
    const row = rowOf('香港 A', p.el)!;
    expect(text(row)).toContain('已更新');
    expect(links(row)).toEqual([
      ['#229 香港 A', listTo(355, '香港 A'), '_blank'],
    ]);
    expect(text(row)).toContain('跟随上游');
    // 没有新建的：不出「新建的商品现在是下架」那句
    expect(p.el.querySelector('.ubr-note')).toBeNull();
    p.unmount();

    const bad = structuredClone(updateImportSample.data) as BatchJob;
    bad.items[0]!.action = 'failed';
    bad.items[0]!.reason = '商品 #229：商品已被删除';
    bad.items[0]!.updates![0] = {
      ...bad.items[0]!.updates![0]!,
      error: '商品已被删除',
      ok: false,
    };
    bad.summary = { failed: 1 };
    const q = await open(bad);
    const r = rowOf('香港 A', q.el)!;
    expect(text(r)).toContain('商品 #229：商品已被删除');
    expect(r.querySelector('.ubr-update .ubr-reason.is-bad')).not.toBeNull();
    expect(r.querySelector('.ubr-ok')).toBeNull();
    q.unmount();
  });

  it('更新了的自定价商品：这次按成本价补的、先没放开的、低于成本的，一行写几处，点「查看」看明细', async () => {
    const job = structuredClone(updateImportSample.data) as BatchJob;
    job.items[0]!.updates![0] = {
      ...job.items[0]!.updates![0]!,
      below_cost: [
        {
          cost: '4100.00',
          cycle_name: '月付',
          plan_id: 12,
          plan_name: '月付',
          price: '500.00',
          quantity: '500',
          range: '101-500个',
          spec_code: 'ip',
          spec_name: 'IP 数量',
        },
      ],
      cost_priced: [
        {
          cycle_name: '月付',
          kind: 'new_option',
          plan_id: 12,
          plan_name: '月付',
          price: '60.00',
          range: '4核',
          spec_code: 'cpu',
          spec_name: 'CPU',
        },
      ],
      held: [
        {
          plans: [
            {
              cycle_name: '年付',
              plan_id: 13,
              plan_name: '年付',
              reason: '上游没给它在这个计费周期的价',
            },
          ],
          range: '101-200个',
          spec_code: 'ip',
          spec_name: 'IP 数量',
          value: '101',
          value_end: '201',
        },
      ],
      mode: 'custom',
      warnings: ['「CPU」4核 是上游新增的，已按上游成本价写进方案「月付」'],
    };
    const p = await open(job);
    const row = rowOf('香港 A', p.el)!;
    const line = row.querySelector('[data-sync-detail="229"]')!;
    // 低于成本 1 处标红；一共 3 处要处理
    expect(text(line)).toContain('要核对 1 处');
    expect(text(line)).toContain('同步规格后有 3 处要处理');
    expect(document.body.querySelector('.modal')).toBeNull();
    await click('查看', line);
    const modal = document.body.querySelector<HTMLElement>('.modal')!;
    expect(modal.dataset.title).toContain('香港 A');
    const body = text(modal);
    expect(body).toContain('低于成本');
    expect(body).toContain('60.00');
    expect(body).toContain('上游没给它在这个计费周期的价');
    expect(body).toContain('「起始数量」填 101，「结束数量」填 201');
    // 批量结果里不给「再同步一次」的按钮
    expect(button('再同步一次', modal)).toBeUndefined();
    expect(body).toContain('「CPU」4核 是上游新增的');
    p.unmount();
  });

  it('更新条目只有提示（老后端没有那几项）：也有地方看', async () => {
    const job = structuredClone(updateImportSample.data) as BatchJob;
    job.items[0]!.updates![0] = {
      ...job.items[0]!.updates![0]!,
      warnings: ['档位价未生成：上游超时'],
    };
    const p = await open(job);
    const line = rowOf('香港 A', p.el)!.querySelector(
      '[data-sync-detail="229"]',
    )!;
    expect(text(line)).toContain('同步规格时有 1 条提示');
    await click('查看', line);
    expect(text(document.body.querySelector('.modal')!)).toContain(
      '档位价未生成：上游超时',
    );
    p.unmount();
  });

  it('对照：更新条目没有这些内容，不多出一行', async () => {
    const p = await open(structuredClone(updateImportSample.data) as BatchJob);
    expect(p.el.querySelector('[data-sync-detail]')).toBeNull();
    p.unmount();
  });

  it('导入后选的是上架：写明客户现在就能买', async () => {
    const job = doneJob();
    job.settings.status = 1;
    const p = await open(job);
    expect(text(p.el)).toContain('新建的商品已经是「上架」，客户现在就能买。');
    p.unmount();
  });

  it('要手填价格：按后端的 needs_manual_price 在新建成功的商品上标红，逐条写规格、原因、周期，给「去计价页手填」', async () => {
    const job = doneJob();
    // 香港 A：后端说不用手填，提示里就算有「手填」两个字也不标
    job.items.find((it) => it.name === '香港 A')!.warnings = [
      '「镜像」的档位不是数值，无法自动按档定价，请在计价页手填',
    ];
    const p = await open(job);
    expect(rowOf('香港 A', p.el)!.querySelector('.ubr-manual')).toBeNull();
    // 十堰 E5（上游 u3，新建成 #230）：付费镜像所有周期都缺价
    const manual = rowOf('十堰 E5', p.el)!.querySelector('.ubr-manual')!;
    expect(text(manual)).toContain('要手填价格');
    expect(
      [...manual.querySelectorAll('.ubr-manual-line')].map((l) =>
        text(l).trim(),
      ),
    ).toEqual([
      '镜像（image_id） 上游有付费镜像（Windows 2019） 缺价的周期：所有周期',
    ]);
    expect(links(manual)).toEqual([
      ['去计价页手填', '/catalog/products/230/pricing', '_blank'],
    ]);
    // 提示照常全列（含「镜像加价需手填」那一句）
    expect(
      [...rowOf('十堰 E5', p.el)!.querySelectorAll('.ubr-warn')].map((w) =>
        text(w).trim(),
      ),
    ).toEqual([
      '上游有付费镜像（Windows 2019），镜像加价需手填',
      '上游周期「两年」本地没有对应的计费周期，已跳过',
    ]);
    expect(text(p.el.querySelector('.ubr-manual-note')!)).toContain(
      '1 个商品有规格要到计价页手填价格',
    );
    p.unmount();
  });

  it('要手填价格：更新已导入的商品也标出来，每个本地商品给计价页的链接', async () => {
    const job = structuredClone(updateImportSample.data) as BatchJob;
    const it0 = job.items[0]!;
    it0.needs_manual_price = true;
    it0.manual_prices = [
      {
        cycle_names: ['年付'],
        cycles: [4],
        reason: '上游没给这几个周期的价',
        spec_code: 'bw',
        spec_name: '带宽',
      },
    ];
    const p = await open(job);
    const row = rowOf('香港 A', p.el)!;
    expect(text(row.querySelector('.ubr-manual-line')!).trim()).toBe(
      '带宽（bw） 上游没给这几个周期的价 缺价的周期：年付',
    );
    expect(links(row.querySelector('.ubr-update')!)).toContainEqual([
      '计价',
      '/catalog/products/229/pricing',
      '_blank',
    ]);
    p.unmount();
  });

  it('老后端（任务里没有 needs_manual_price）：照旧按提示里的「手填」认', async () => {
    const job = doneJob();
    for (const it of job.items) {
      delete it.needs_manual_price;
      delete it.manual_prices;
    }
    const p = await open(job);
    const row = rowOf('十堰 E5', p.el)!;
    expect(
      [...row.querySelectorAll('.ubr-manual-line')].map((l) => text(l).trim()),
    ).toEqual(['上游有付费镜像（Windows 2019），镜像加价需手填']);
    expect(
      [...row.querySelectorAll('.ubr-warn')].map((w) => text(w).trim()),
    ).toEqual(['上游周期「两年」本地没有对应的计费周期，已跳过']);
    p.unmount();
  });

  it('「去商品列表」：只新建了一个分类就直接筛到它，否则不带筛选；「再导一批」', async () => {
    const p = await open(doneJob());
    await click('去商品列表', p.el);
    await click('再导一批', p.el);
    expect(p.state.events).toEqual([['products', undefined], ['again']]);
    p.unmount();
    const one = doneJob();
    one.created_categories = [one.created_categories![0]!];
    const q = await open(one);
    await click('去商品列表', q.el);
    expect(q.state.events).toEqual([['products', 355]]);
    q.unmount();
  });

  it('取不到进度：提示已停止自动刷新，给「再试」；任务不存在照后端的原话，并说明建好的商品不受影响', async () => {
    const p = await open(runningJob(), {
      pollError: '请求超时，请稍后再试',
      pollStopped: 'failed',
    });
    expect(text(p.el)).toContain('暂时取不到导入的进度，已停止自动刷新');
    expect(text(p.el)).toContain('请求超时，请稍后再试');
    await click('再试', p.el);
    expect(p.state.events).toEqual([['retry']]);
    p.unmount();

    const q = await open(runningJob(), {
      pollError:
        '任务不存在或已过期（任务跑完后只保留 2 小时，服务重启后也会清空）',
      pollStopped: 'gone',
    });
    expect(text(q.el)).toContain(
      '任务不存在或已过期（任务跑完后只保留 2 小时，服务重启后也会清空）',
    );
    expect(text(q.el)).toContain('已经建好的商品不受影响');
    q.unmount();
  });

  it('按结果筛：只看失败的', async () => {
    const p = await open(doneJob());
    expect(p.el.querySelectorAll('tr.el-table__row')).toHaveLength(6);
    const radio = [...p.el.querySelectorAll('.ubr-bar label')].find((l) =>
      text(l).includes('失败 1'),
    )!;
    (radio.querySelector('input') as HTMLInputElement).click();
    await tick();
    const rows = [...p.el.querySelectorAll('tr.el-table__row')];
    expect(rows).toHaveLength(1);
    expect(text(rows[0]!)).toContain('导入时失败');
    p.unmount();
  });
});

describe('批量导入 · 导入结果：设置是上架、要先填价格的先按下架建（2.6.3.1 product-3）', () => {
  const HELD =
    '选了导入后上架，但「镜像」要先在计价页填价格（不填就按 0 元或低一档卖），这个商品先按下架建：填好价格再上架';
  /** 设置是上架、十堰 E5 要手填价格，后端先按下架建了 */
  function heldJob() {
    const job = doneJob();
    job.settings.status = 1;
    const e5 = job.items.find((it) => it.name === '十堰 E5')!;
    e5.held_offline = true;
    e5.warnings = [...e5.warnings, HELD];
    job.summary = { ...job.summary, held_offline: 1 };
    return job;
  }

  it('汇总多一句「1 个商品需先填价格才能上架，已先建为「下架」。」；「已经上架」那句只算真上架了的', async () => {
    const p = await open(heldJob());
    expect(text(p.el.querySelector('.ubr-held-note')!).trim()).toBe(
      '1 个商品需先填价格才能上架，已先建为「下架」。',
    );
    expect(text(p.el)).toContain(
      '新建的商品里有 1 个已「上架」，客户现在就能买。',
    );
    expect(text(p.el)).not.toContain('新建的商品已经是「上架」');
    p.unmount();
  });

  it('那一行标「先下架（待填价）」，后端那句提示照常列；别的行没有', async () => {
    const p = await open(heldJob());
    const row = rowOf('十堰 E5', p.el)!;
    expect(text(row.querySelector('.ubr-held')!).trim()).toBe(
      '先下架（待填价）',
    );
    expect(text(row)).toContain(HELD);
    expect(p.el.querySelectorAll('.ubr-held')).toHaveLength(1);
    p.unmount();
  });

  it('新建的全是先按下架建的：不再说「客户现在就能买」', async () => {
    const job = heldJob();
    job.items.find((it) => it.name === '香港 A')!.held_offline = true;
    job.summary = { ...job.summary, held_offline: 2 };
    const p = await open(job);
    expect(text(p.el)).toContain(
      '2 个商品需先填价格才能上架，已先建为「下架」。',
    );
    expect(text(p.el)).not.toContain('客户现在就能买');
    p.unmount();
  });

  it('老后端（没有 held_offline）：和以前一样', async () => {
    const job = doneJob();
    job.settings.status = 1;
    const p = await open(job);
    expect(p.el.querySelector('.ubr-held-note')).toBeNull();
    expect(p.el.querySelectorAll('.ubr-held')).toHaveLength(0);
    expect(text(p.el)).toContain('新建的商品已经是「上架」，客户现在就能买。');
    p.unmount();
  });
});
