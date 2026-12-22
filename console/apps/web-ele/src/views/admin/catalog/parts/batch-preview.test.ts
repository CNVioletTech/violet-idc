import type { BatchJob } from '#/api/admin-upstream-batch';

import { h, reactive } from 'vue';

import { beforeEach, describe, expect, it, vi } from 'vitest';

import previewSample from '#/admin/upstream-batch-samples/preview-job.json';
import updatePreviewSample from '#/admin/upstream-batch-samples/update-preview-job.json';

import { button, click, mount, rowOf, text, tick } from './batch-test-kit';

/**
 * 批量导入第四步：预览。组件用真的，任务是后端测试存下来的真实出参（upstream-batch-samples/preview-job.json）：
 * 六个商品——香港 A、十堰 E5、导入时失败 三个「新建」（月付 36.10 → 54.15、年付 361.00 → 541.50），
 * 香港 B「失败」（上游报价没有拿全）、通用产品「不支持」、早就导过的「跳过」；要新建 3 个分类、1 个资源类型。
 * 确认框（ElMessageBox.confirm）换成假的，好看它问了什么。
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
const confirm = vi.fn(async (..._a: any[]): Promise<any> => 'confirm');
vi.mock('element-plus', async (orig) => {
  const m: any = await orig();
  return { ...m, ElMessageBox: { ...m.ElMessageBox, confirm } };
});

const { default: BatchPreviewPart } = await import('./batch-preview.vue');

const SUF = '1796436893156974000';
/** 跑完的预览，有效期从现在起还有 minutes 分钟（负数 = 已经过期） */
function doneJob(minutes = 20): BatchJob {
  const job = structuredClone(previewSample.data) as BatchJob;
  job.valid_until = new Date(Date.now() + minutes * 60_000).toISOString();
  return job;
}
/** 还在跑的预览：前两个读完了，后面四个没轮到 */
function runningJob(): BatchJob {
  const job = doneJob();
  job.status = 'running';
  job.done = 2;
  delete job.valid_until;
  delete job.finished_at;
  job.items = job.items.map((it, i) =>
    i < 2
      ? it
      : {
          action: 'pending',
          group_id: it.group_id,
          group_name: it.group_name,
          kind: it.kind,
          kind_name: it.kind_name,
          name: it.name,
          type: it.type,
          type_name: it.type_name,
          upstream_id: it.upstream_id,
          warnings: [],
        },
  );
  job.summary = { create: 1, failed: 1, pending: 4 };
  return job;
}

async function open(job: BatchJob, extra: Record<string, any> = {}) {
  const state = reactive({
    events: [] as string[],
    job,
  });
  const on = (name: string) => () => state.events.push(name);
  const m = mount(() =>
    h(BatchPreviewPart as any, {
      canImport: true,
      canPreview: true,
      categories: [{ id: 354, name: '云服务器', parent_id: 0 }],
      ...extra,
      job: state.job,
      onBack: on('back'),
      onDropFailed: on('dropFailed'),
      onImport: on('import'),
      onRepreview: on('repreview'),
      onResult: on('result'),
      onRetry: on('retry'),
    }),
  );
  await tick();
  return { ...m, state };
}
const importButton = (el: HTMLElement) =>
  [...el.querySelectorAll('button')].find((b) =>
    (b.textContent || '').includes('确认导入'),
  ) as HTMLButtonElement | undefined;

beforeEach(() => {
  document.body.innerHTML = '';
  confirm.mockClear();
  confirm.mockResolvedValue('confirm');
});

describe('批量导入 · 预览', () => {
  it('跑的时候：进度条和「已读几个」，读完的先列出来，没轮到的写排队中；不能导入', async () => {
    const p = await open(runningJob());
    expect(text(p.el)).toContain('预览中');
    expect(text(p.el)).toContain('已读 2 / 6 个商品');
    expect(p.el.querySelector('.el-progress')).not.toBeNull();
    expect(text(p.el)).toContain('33%');
    expect(text(rowOf('香港 A', p.el)!)).toContain('新建');
    expect(text(rowOf('十堰 E5', p.el)!)).toContain('排队中');
    // 没跑完不出汇总、不出有效期
    expect(p.el.querySelector('.ubp-summary')).toBeNull();
    expect(importButton(p.el)!.disabled).toBe(true);
    expect(text(p.el)).toContain('等预览跑完才能导入');
    p.unmount();
  });

  it('跑完：各种结果的个数、会新建几个分类和资源类型、分类和资源类型的安排', async () => {
    const p = await open(doneJob());
    expect(text(p.el)).toContain('预览完成');
    const sum = text(p.el.querySelector('.ubp-summary')!);
    expect(sum).toContain('新建 3');
    expect(sum).toContain('更新 0');
    expect(sum).toContain('跳过 1');
    expect(sum).toContain('不支持 1');
    expect(sum).toContain('失败 1');
    expect(sum).toContain('会新建 3 个分类、1 个资源类型');
    const plans = text(p.el.querySelector('.ubp-plans')!);
    // 香港 CN2 那组：新建分类，挂在已有一级分类 #354（云服务器）下
    expect(plans).toContain(`新建分类「香港CN2${SUF}」，挂在「云服务器」下`);
    expect(plans).toContain(`新建一级分类「十堰物理${SUF}」`);
    expect(plans).toContain(
      '用已有资源类型「BI 云服务器」（业务线：云服务器）',
    );
    expect(plans).toContain(
      '新建资源类型「BI 上游·物理服务器」，归到「物理服务器」业务线',
    );
    p.unmount();
  });

  it('逐个商品：每个周期的上游价、售价、毛利，默认配置，规格数，后端的提示', async () => {
    const p = await open(doneJob());
    const row = rowOf('香港 A', p.el)!;
    expect(text(row)).toContain('新建');
    const prices = [...row.querySelectorAll('.ubp-prices tbody tr')].map((tr) =>
      [...tr.querySelectorAll('td')].map((td) => text(td).trim()),
    );
    expect(prices).toEqual([
      ['月付', '36.10', '54.15', '18.05'],
      ['年付', '361.00', '541.50', '180.50'],
    ]);
    expect(text(row)).toContain('默认配置：1核·1GB·1Mbps');
    expect(text(row)).toContain('规格 5 项，其中 4 项上游带档位价');
    expect(text(row)).toContain(
      '上游周期「两年」本地没有对应的计费周期，已跳过',
    );
    expect(text(row)).toContain(`香港CN2${SUF} · mf_cloud · 云服务器`);
    // 汇率是 1：不写折算那句
    expect(text(row)).not.toContain('折成本位币再加价');
    p.unmount();
  });

  it('失败、不支持、跳过：后端的原话写在行里；跳过的列出已经对应的本地商品', async () => {
    const p = await open(doneJob());
    const failed = rowOf('香港 B', p.el)!;
    expect(text(failed)).toContain('失败');
    expect(text(failed)).toContain(
      '上游报价没有拿全（年付 2 核算价超时）。多半是上游临时波动，请等一两分钟再试；反复出现请检查上游商品的档位配置',
    );
    expect(failed.querySelector('.ubp-reason.is-bad')).not.toBeNull();
    expect(text(rowOf('通用产品', p.el)!)).toContain('通用产品不支持');
    const skip = rowOf('早就导过的', p.el)!;
    expect(text(skip)).toContain('已导入过（商品 #228「老商品」），按设置跳过');
    expect(skip.querySelector('a')!.dataset.to).toBe(
      JSON.stringify({
        path: '/catalog/products',
        query: { category_id: '354', name: '老商品' },
      }),
    );
    p.unmount();
  });

  it('毛利为负标红；上游不是本位币标价时写明汇率', async () => {
    const job = doneJob();
    const a = job.items[0]!;
    a.cycles![0]!.margin = '-3.20';
    a.currency = 'USD';
    a.convert_rate = '7.2';
    const p = await open(job);
    const row = rowOf('香港 A', p.el)!;
    const cells = [...row.querySelectorAll('.ubp-prices tbody tr')].map((tr) =>
      tr.querySelector('td:last-child'),
    );
    expect(cells[0]!.className).toContain('ubp-neg');
    expect(cells[1]!.className).not.toContain('ubp-neg');
    expect(text(row)).toContain('上游价 （USD）');
    expect(text(row)).toContain(
      '上游按 USD 标价，按汇率 1 USD = 7.2 折成本位币再加价',
    );
    p.unmount();
  });

  it('要手填价格：按后端的 needs_manual_price 标红，逐条写规格、原因、缺哪些周期；提示照常全列', async () => {
    const job = doneJob();
    // 香港 A：后端说不用手填，提示里就算有「手填」两个字也不标（不再按字认）
    const hk = job.items.find((it) => it.name === '香港 A')!;
    hk.warnings = [
      '「镜像」的档位不是数值，无法自动按档定价，请在计价页手填',
      '上游周期「两年」本地没有对应的计费周期，已跳过',
    ];
    const p = await open(job);
    const hkRow = rowOf('香港 A', p.el)!;
    expect(hkRow.querySelector('.ubp-manual')).toBeNull();
    expect(hkRow.querySelectorAll('.ubp-warn')).toHaveLength(2);
    // 十堰 E5（上游 u3）：样例里 needs_manual_price=true，付费镜像所有周期都缺价
    const syRow = rowOf('十堰 E5', p.el)!;
    const manual = syRow.querySelector('.ubp-manual')!;
    expect(text(manual)).toContain('要手填价格');
    const lines = [...manual.querySelectorAll('.ubp-manual-line')].map((l) =>
      text(l).trim(),
    );
    expect(lines).toEqual([
      '镜像（image_id） 上游有付费镜像（Windows 2019） 缺价的周期：所有周期',
    ]);
    // 后端的两句提示（含「镜像加价需手填」那句）照常列
    expect(
      [...syRow.querySelectorAll('.ubp-warn')].map((w) => text(w).trim()),
    ).toEqual([
      '上游有付费镜像（Windows 2019），镜像加价需手填',
      '上游周期「两年」本地没有对应的计费周期，已跳过',
    ]);
    // 汇总下面写明几个商品要手填
    expect(text(p.el.querySelector('.ubp-manual-note')!)).toContain(
      '其中 1 个商品有规格要导入后到计价页手填价格',
    );
    p.unmount();
  });

  it('要手填价格：只缺几个周期的写出是哪几个周期', async () => {
    const job = doneJob();
    const sy = job.items.find((it) => it.name === '十堰 E5')!;
    sy.manual_prices = [
      {
        cycle_names: ['月付', '年付'],
        cycles: [1, 4],
        reason: '上游没给这几个周期的价',
        spec_code: 'bw',
        spec_name: '带宽',
      },
    ];
    const p = await open(job);
    expect(
      text(rowOf('十堰 E5', p.el)!.querySelector('.ubp-manual-line')!).trim(),
    ).toBe('带宽（bw） 上游没给这几个周期的价 缺价的周期：月付、年付');
    p.unmount();
  });

  it('老后端（任务里没有 needs_manual_price）：照旧按提示里的「手填」认，标红的那句不在普通提示里重复', async () => {
    const job = doneJob();
    for (const it of job.items) {
      delete it.needs_manual_price;
      delete it.manual_prices;
    }
    const p = await open(job);
    const row = rowOf('十堰 E5', p.el)!;
    expect(
      [...row.querySelectorAll('.ubp-manual-line')].map((l) => text(l).trim()),
    ).toEqual(['上游有付费镜像（Windows 2019），镜像加价需手填']);
    expect(
      [...row.querySelectorAll('.ubp-warn')].map((w) => text(w).trim()),
    ).toEqual(['上游周期「两年」本地没有对应的计费周期，已跳过']);
    expect(rowOf('香港 A', p.el)!.querySelector('.ubp-manual')).toBeNull();
    p.unmount();
  });

  it('有效期：倒计时；过期了提示重新预览、不能导入', async () => {
    const p = await open(doneJob(20));
    expect(text(p.el)).toMatch(
      /这次预览还能用 (19:5\d|20:00)（到 \d\d:\d\d），过期要重新预览。/,
    );
    expect(importButton(p.el)!.disabled).toBe(false);
    p.unmount();

    const q = await open(doneJob(-1));
    expect(text(q.el)).toContain(
      '这次预览已经过了 30 分钟的有效期，上游价格可能变了，不能再按它导入。请重新预览。',
    );
    expect(importButton(q.el)!.disabled).toBe(true);
    await click('重新预览', q.el);
    expect(q.state.events).toEqual(['repreview']);
    q.unmount();
  });

  it('确认导入：先问一次（写明新建几个、会建几个分类、导入后的状态、哪些不会导），确认了才导', async () => {
    const p = await open(doneJob());
    expect(text(importButton(p.el)!).trim()).toBe('确认导入（新建 3、更新 0）');
    confirm.mockRejectedValueOnce('cancel');
    importButton(p.el)!.click();
    await tick();
    expect(confirm).toHaveBeenCalledTimes(1);
    const asked = String(confirm.mock.calls[0]![0]);
    expect(asked).toContain('按这次预览的结果导入：新建 3 个商品，更新 0 个。');
    expect(asked).toContain('会新建 3 个分类、1 个资源类型。');
    expect(asked).toContain('新建的商品导入后是「下架」。');
    expect(asked).toContain('跳过 1 个、不支持 1 个、失败 1 个，这些不会导。');
    expect(asked).toContain('其中 1 个商品有规格要导入后到计价页手填价格。');
    expect(asked).toContain('写进去的价格就是这里看到的价格。');
    expect(p.state.events).toEqual([]);
    importButton(p.el)!.click();
    await tick();
    expect(p.state.events).toEqual(['import']);
    p.unmount();
  });

  it('有失败的：可以一键取消勾选失败的并重新预览；没有失败的不出这个按钮', async () => {
    const p = await open(doneJob());
    await click('取消勾选失败的并重新预览', p.el);
    expect(p.state.events).toEqual(['dropFailed']);
    p.unmount();
    const job = doneJob();
    job.items = job.items.filter((it) => it.action !== 'failed');
    job.summary = { ...job.summary, failed: 0 };
    const q = await open(job);
    expect(button('取消勾选失败的并重新预览', q.el)).toBeUndefined();
    q.unmount();
  });

  it('没有要新建或更新的：不能导入并写明', async () => {
    const job = doneJob();
    job.items = job.items.filter((it) => it.action === 'skip');
    job.summary = { skip: 1 };
    const p = await open(job);
    expect(importButton(p.el)!.disabled).toBe(true);
    expect(text(p.el)).toContain('预览里没有要新建或更新的商品');
    p.unmount();
  });

  it('更新已导入的：每个本地商品是跟随上游还是自定价、价格会变几处、后端的说明；算不了的写导入时再算，更新不了的标红', async () => {
    const job = structuredClone(updatePreviewSample.data) as BatchJob;
    job.valid_until = new Date(Date.now() + 600_000).toISOString();
    job.items[0]!.updates!.push(
      {
        changes: -1,
        endpoint_id: 0,
        mode: 'custom',
        name: '香港 A 自定价',
        note: '自定价商品：只同步规格，价格是运营自己定的，不动',
        product_id: 230,
      },
      {
        changes: -1,
        endpoint_id: 0,
        error: '读不到这个商品的跟随上游设置',
        mode: 'follow',
        name: '香港 A 旧',
        note: '',
        product_id: 23,
      },
    );
    const p = await open(job);
    const row = rowOf('香港 A', p.el)!;
    expect(text(row)).toContain('更新');
    const ups = [...row.querySelectorAll('.ubp-update')].map((u) => text(u));
    expect(ups[0]).toContain('#229 香港 A');
    expect(ups[0]).toContain('跟随上游');
    expect(ups[0]).toContain('价格会变 8 处');
    expect(ups[0]).toContain(
      '跟随上游：按上游重建规格和价格，加价规则换成这次的',
    );
    expect(ups[1]).toContain('自定价');
    expect(ups[1]).toContain('价格变化导入时再算');
    expect(ups[2]).toContain('读不到这个商品的跟随上游设置');
    expect(ups[2]).not.toContain('价格变化导入时再算');
    expect(text(importButton(p.el)!).trim()).toBe('确认导入（新建 0、更新 1）');
    p.unmount();
  });

  it('这次预览已经导入过：不再出确认导入，给「看导入结果」', async () => {
    const job = doneJob();
    job.import_id = 'bi1';
    const p = await open(job);
    expect(text(p.el)).toContain('这次预览已经导入过了，不会再导第二遍。');
    expect(importButton(p.el)).toBeUndefined();
    await click('看导入结果', p.el);
    expect(p.state.events).toEqual(['result']);
    p.unmount();
  });

  it('预览没跑完（超时）写后端的原因；被新的预览取代写明作废；都不能导入', async () => {
    const failed = runningJob();
    failed.status = 'failed';
    failed.error = '预览超过 90 分钟还没跑完（上游太慢或勾得太多），请分批预览';
    const p = await open(failed);
    expect(text(p.el)).toContain('预览失败');
    expect(text(p.el)).toContain(
      '预览超过 90 分钟还没跑完（上游太慢或勾得太多），请分批预览',
    );
    expect(importButton(p.el)!.disabled).toBe(true);
    p.unmount();

    const canceled = runningJob();
    canceled.status = 'canceled';
    const q = await open(canceled);
    expect(text(q.el)).toContain('已作废');
    expect(text(q.el)).toContain('这次预览已经作废');
    expect(importButton(q.el)!.disabled).toBe(true);
    q.unmount();
  });

  it('取不到进度：提示已停止自动刷新，给「再试」；任务不存在照后端的原话', async () => {
    const p = await open(runningJob(), {
      pollError: '网络连接失败，请检查网络',
      pollStopped: 'failed',
    });
    expect(text(p.el)).toContain('暂时取不到预览的进度，已停止自动刷新');
    expect(text(p.el)).toContain('网络连接失败，请检查网络');
    await click('再试', p.el);
    expect(p.state.events).toEqual(['retry']);
    p.unmount();

    const q = await open(runningJob(), {
      pollError:
        '任务不存在或已过期（任务跑完后只保留 2 小时，服务重启后也会清空）',
      pollStopped: 'gone',
    });
    expect(text(q.el)).toContain(
      '任务不存在或已过期（任务跑完后只保留 2 小时，服务重启后也会清空）',
    );
    q.unmount();
  });

  it('起导入被后端拒绝：原话显示；没有导入的权限点：按钮点不了并写明', async () => {
    const p = await open(doneJob(), {
      error: '这个上游正在导入（任务 bi123），等它跑完再导',
    });
    expect(text(p.el)).toContain('导入没有开始');
    expect(text(p.el)).toContain(
      '这个上游正在导入（任务 bi123），等它跑完再导',
    );
    p.unmount();
    const q = await open(doneJob(), { canImport: false });
    expect(importButton(q.el)!.disabled).toBe(true);
    expect(text(q.el)).toContain('没有「商品-批量导入」的权限');
    q.unmount();
  });

  it('按结果筛：只看失败的', async () => {
    const p = await open(doneJob());
    expect(p.el.querySelectorAll('tr.el-table__row')).toHaveLength(6);
    const radio = [...p.el.querySelectorAll('.ubp-bar label')].find((l) =>
      text(l).includes('失败 1'),
    )!;
    (radio.querySelector('input') as HTMLInputElement).click();
    await tick();
    const rows = [...p.el.querySelectorAll('tr.el-table__row')];
    expect(rows).toHaveLength(1);
    expect(text(rows[0]!)).toContain('香港 B');
    // 个数为 0 的结果不出筛选项
    expect(text(p.el.querySelector('.ubp-bar')!)).not.toContain('更新 0');
    p.unmount();
  });

  it('上一步回去改设置', async () => {
    const p = await open(doneJob());
    await click('上一步（改设置）', p.el);
    expect(p.state.events).toEqual(['back']);
    p.unmount();
  });
});

describe('批量导入 · 预览：设置是上架、要先填价格的先按下架建（2.6.3.1 product-3）', () => {
  const HELD =
    '选了导入后上架，但「镜像」要先在计价页填价格（不填就按 0 元或低一档卖），这个商品先按下架建：填好价格再上架';
  it('held_offline 的那一行标「先下架（待填价）」，后端那句提示照常列；别的行没有', async () => {
    const job = doneJob();
    job.settings.status = 1;
    const e5 = job.items.find((it) => it.name === '十堰 E5')!;
    e5.held_offline = true;
    e5.warnings = [...e5.warnings, HELD];
    const p = await open(job);
    const row = rowOf('十堰 E5', p.el)!;
    const tag = row.querySelector('.ubp-held');
    expect(text(tag!).trim()).toBe('先下架（待填价）');
    expect(tag!.classList.contains('el-tag--warning')).toBe(true);
    expect(text(row)).toContain(HELD);
    expect(rowOf('香港 A', p.el)!.querySelector('.ubp-held')).toBeNull();
    expect(p.el.querySelectorAll('.ubp-held')).toHaveLength(1);
    p.unmount();
  });

  it('老后端（没有 held_offline）：不标', async () => {
    const job = doneJob();
    job.settings.status = 1;
    const p = await open(job);
    expect(p.el.querySelectorAll('.ubp-held')).toHaveLength(0);
    p.unmount();
  });

  it('确认导入：有要先填价格的，写明其中几个会先建为「下架」，不再只说导入后是「上架」', async () => {
    const job = doneJob();
    job.settings.status = 1;
    job.items.find((it) => it.name === '十堰 E5')!.held_offline = true;
    const p = await open(job);
    confirm.mockRejectedValueOnce('cancel');
    importButton(p.el)!.click();
    await tick();
    const asked = String(confirm.mock.calls[0]![0]);
    expect(asked).toContain(
      '新建的商品导入后是「上架」，但其中 1 个需先填价格才能上架，会先建为「下架」。',
    );
    expect(asked).not.toContain('新建的商品导入后是「上架」。');
    p.unmount();
  });

  it('确认导入：选上架、没有要先填价格的（或老后端）：照旧写导入后是「上架」', async () => {
    const job = doneJob();
    job.settings.status = 1;
    const p = await open(job);
    confirm.mockRejectedValueOnce('cancel');
    importButton(p.el)!.click();
    await tick();
    const asked = String(confirm.mock.calls[0]![0]);
    expect(asked).toContain('新建的商品导入后是「上架」。');
    expect(asked).not.toContain('先建为「下架」');
    p.unmount();
  });
});
