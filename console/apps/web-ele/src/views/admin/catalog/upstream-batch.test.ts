import type {
  BatchCatalog,
  BatchEndpoint,
  BatchJob,
} from '#/api/admin-upstream-batch';

import { h } from 'vue';

import { beforeEach, describe, expect, it, vi } from 'vitest';

import catalogSample from '#/admin/upstream-batch-samples/catalog.json';
import importSample from '#/admin/upstream-batch-samples/import-job.json';
import previewSample from '#/admin/upstream-batch-samples/preview-job.json';

import {
  button,
  checkboxIn,
  click,
  mount,
  rowOf,
  text,
  tick,
} from './parts/batch-test-kit';

/**
 * 从上游批量导入：整页走一遍。页面和五步的组件都用真的，接口用假的——返回的是后端测试存下来的真实出参
 * （admin/upstream-batch-samples/）。轮询用真的那个（admin/job-poll.ts），只把间隔调到 20 毫秒。
 *  - 选接入点 → 目录 → 勾选 → 设置 → 预览（轮询到跑完）→ 确认导入 → 结果（轮询到跑完）；
 *  - 后端不收预览 / 导入时原话显示；连点导入只发一次；
 *  - 取不到进度、任务已经不存在；
 *  - 刷新页面（地址上带 ?job=）、关掉再打开（这台浏览器记着任务）接着看；
 *  - 换上游、再导一批、去商品列表。
 */
const kit = vi.hoisted(() => ({
  error: vi.fn(),
  success: vi.fn(),
  warning: vi.fn(),
}));
const perms = vi.hoisted(() => ({ deny: new Set<string>() }));
vi.mock('#/admin/kit', async () => {
  const { h: hh } = await import('vue');
  const Box = (p: any, { slots }: any) =>
    hh('div', [
      slots.crumb?.(),
      p.header ?? slots.header?.(),
      slots.extra?.(),
      slots.default?.(),
    ]);
  const Modal = (p: any, { slots }: any) =>
    p.modelValue
      ? hh('div', { class: 'modal' }, [slots.default?.(), slots.footer?.()])
      : null;
  return {
    hasPermission: (p: string) => !perms.deny.has(p),
    KitCard: Box,
    KitMessage: kit,
    KitModal: Modal,
    KitPage: Box,
    t: (s: string, p?: Record<string, any>) =>
      s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? '')),
  };
});
const nav = vi.hoisted(() => ({
  push: vi.fn(),
  query: {} as Record<string, string>,
  replace: vi.fn(),
}));
vi.mock('vue-router', () => ({
  useRoute: () => ({
    path: '/catalog/products/upstream-batch',
    get query() {
      return nav.query;
    },
  }),
  useRouter: () => ({
    push: nav.push,
    replace: (to: any) => {
      nav.replace(to);
      nav.query = { ...to.query };
    },
  }),
}));
vi.mock('#/api/request', () => ({ PERMISSION_DENIED: 30_004 }));
vi.mock('#/admin/job-poll', async (orig) => {
  const m: any = await orig();
  return {
    createJobPoll: (o: any) => m.createJobPoll({ ...o, interval: 20 }),
  };
});
const confirm = vi.fn(async (..._a: any[]): Promise<any> => 'confirm');
vi.mock('element-plus', async (orig) => {
  const m: any = await orig();
  return { ...m, ElMessageBox: { ...m.ElMessageBox, confirm } };
});

const SUF = '1796436893156974000';
const id = (n: number) => `u${n}-${SUF}`;
const EP: BatchEndpoint = {
  base_url: 'https://up.example.com',
  enabled: true,
  endpoint_id: 3,
  plugin: 'zjmf',
  plugin_title: '魔方业务系统(v10)上游',
  title: '示例上游',
};
const EP2: BatchEndpoint = {
  base_url: 'https://fin.example.com',
  enabled: true,
  endpoint_id: 0,
  plugin: 'mofang_finance',
  plugin_title: '魔方财务(老财务)上游',
  title: '全局配置',
};
const catalog = () => structuredClone(catalogSample.data) as BatchCatalog;
/** 跑完的预览（有效期从现在起 20 分钟）；running 为真是还在跑的 */
function previewJob(running = false): BatchJob {
  const job = structuredClone(previewSample.data) as BatchJob;
  if (running) {
    job.status = 'running';
    job.done = 2;
    delete job.valid_until;
    job.summary = { create: 1, failed: 1, pending: 4 };
  } else {
    job.valid_until = new Date(Date.now() + 20 * 60_000).toISOString();
  }
  return job;
}
function importJob(running = false): BatchJob {
  const job = structuredClone(importSample.data) as BatchJob;
  if (running) {
    job.status = 'running';
    job.done = 1;
    job.summary = { created: 1, pending: 5 };
  }
  return job;
}
class ApiFail extends Error {
  code: number;
  constructor(message: string, code: number) {
    super(message);
    this.code = code;
  }
}

const api = {
  BATCH_JOB_GONE: 60_104,
  getBaseCurrencyCode: vi.fn(async () => 'CNY'),
  getBatchCatalog: vi.fn(async (..._a: any[]) => catalog()),
  getBatchJob: vi.fn(async (..._a: any[]): Promise<BatchJob> => previewJob()),
  listBatchEndpoints: vi.fn(async () => [EP]),
  listLocalCategories: vi.fn(async () => [
    { id: 354, name: '云服务器', parent_id: 0 },
  ]),
  startBatchImport: vi.fn(
    async (..._a: any[]): Promise<BatchJob> => importJob(true),
  ),
  startBatchPreview: vi.fn(
    async (..._a: any[]): Promise<BatchJob> => previewJob(true),
  ),
};
vi.mock('#/api/admin-upstream-batch', () => api);

const { default: UpstreamBatchPage } = await import('./upstream-batch.vue');

const JOB_KEY = 'smart_admin_upstream_batch_job';
async function open() {
  const m = mount(() => h(UpstreamBatchPage as any));
  await tick();
  return m;
}
/** 等轮询走几轮 */
const wait = async (ms = 120) => {
  await new Promise((r) => setTimeout(r, ms));
  await tick();
};
/** 现在在第几步（步骤条上正在进行的那一个） */
const stepNow = (el: HTMLElement) =>
  text(el.querySelector('.el-step__title.is-process')!).trim();
/** 从选接入点走到设置：读目录、全选、下一步 */
async function toSettings(el: HTMLElement) {
  await click('读取上游目录', el);
  const all = checkboxIn(el.querySelector('.ubc-group') as HTMLElement)!;
  all.click();
  await tick();
  await click('下一步：设置', el);
}
const importButton = () =>
  [...document.querySelectorAll('button')].find((b) =>
    (b.textContent || '').includes('确认导入'),
  ) as HTMLButtonElement;

beforeEach(() => {
  document.body.innerHTML = '';
  localStorage.clear();
  nav.query = {};
  perms.deny.clear();
  for (const f of [kit.error, kit.success, kit.warning, nav.push, nav.replace])
    f.mockClear();
  confirm.mockClear();
  confirm.mockResolvedValue('confirm');
  api.getBaseCurrencyCode.mockReset().mockResolvedValue('CNY');
  api.getBatchCatalog.mockReset().mockImplementation(async () => catalog());
  api.getBatchJob.mockReset().mockImplementation(async () => previewJob());
  api.listBatchEndpoints.mockReset().mockResolvedValue([EP]);
  api.listLocalCategories
    .mockReset()
    .mockResolvedValue([{ id: 354, name: '云服务器', parent_id: 0 }]);
  api.startBatchImport
    .mockReset()
    .mockImplementation(async () => importJob(true));
  api.startBatchPreview
    .mockReset()
    .mockImplementation(async () => previewJob(true));
});

describe('从上游批量导入 · 整页', () => {
  it('五步走完：选接入点 → 目录 → 勾选 → 设置 → 预览（轮询到跑完）→ 确认导入 → 结果（轮询到跑完）', async () => {
    const p = await open();
    expect(stepNow(p.el)).toBe('选接入点');
    expect(text(p.el)).toContain('示例上游');

    await click('读取上游目录', p.el);
    expect(api.getBatchCatalog).toHaveBeenCalledWith(
      expect.objectContaining({ endpoint_id: 3, plugin: 'zjmf' }),
      false,
    );
    expect(stepNow(p.el)).toBe('勾选商品');
    checkboxIn(p.el.querySelector('.ubc-group') as HTMLElement)!.click();
    await tick();
    expect(text(p.el)).toContain('已选 5 个');

    await click('下一步：设置', p.el);
    expect(stepNow(p.el)).toBe('导入设置');
    expect(api.listLocalCategories).toHaveBeenCalledTimes(1);
    expect(text(p.el)).toContain(
      '这次勾了 5 个商品：要新建 4 个，已导入过 1 个',
    );

    // 预览：先回一个还在跑的任务，一直轮询到后端说跑完
    let finished = false;
    api.getBatchJob.mockImplementation(async () =>
      finished ? previewJob() : previewJob(true),
    );
    await click('开始预览', p.el);
    expect(api.startBatchPreview).toHaveBeenCalledTimes(1);
    const body = api.startBatchPreview.mock.calls[0]![0];
    expect(body).toMatchObject({
      endpoint_id: 3,
      items: [
        { id: id(1) },
        { id: id(2) },
        { id: id(3) },
        { id: id(5) },
        { id: id(6) },
      ],
      markup: { basis: 'cost', rounding: 'cent', type: 'fixed', value: '0' },
      on_existing: 'skip',
      plugin: '',
      status: 2,
      update_markup: false,
    });
    expect(Object.keys(body.groups)).toHaveLength(3);
    expect(body.resource_types).toEqual({
      dedicated: { action: 'existing', resource_type_id: 213 },
      vm: { action: 'existing', resource_type_id: 213 },
    });
    expect(stepNow(p.el)).toBe('预览');
    expect(text(p.el)).toContain('已读 2 / 6 个商品');
    // 任务 id 记在地址上和这台浏览器里
    expect(nav.query.job).toBe(previewSample.data.id);
    expect(JSON.parse(localStorage.getItem(JOB_KEY)!)).toMatchObject({
      id: previewSample.data.id,
      type: 'preview',
    });

    // 还在跑：一直在取进度
    await wait();
    const whileRunning = api.getBatchJob.mock.calls.length;
    expect(whileRunning).toBeGreaterThanOrEqual(2);
    expect(text(p.el)).toContain('已读 2 / 6 个商品');
    finished = true;
    await wait();
    expect(text(p.el)).toContain('预览完成');
    expect(text(p.el)).toContain('会新建 3 个分类、1 个资源类型');
    expect(api.getBatchJob).toHaveBeenLastCalledWith(previewSample.data.id);
    // 跑完就不再取
    const after = api.getBatchJob.mock.calls.length;
    await wait();
    expect(api.getBatchJob).toHaveBeenCalledTimes(after);

    // 导入：先回还在跑的，轮询到跑完
    api.getBatchJob.mockReset();
    finished = false;
    api.getBatchJob.mockImplementation(async () =>
      finished ? importJob() : importJob(true),
    );
    importButton().click();
    await tick();
    expect(confirm).toHaveBeenCalledTimes(1);
    expect(api.startBatchImport).toHaveBeenCalledWith(previewSample.data.id);
    expect(stepNow(p.el)).toBe('导入结果');
    expect(text(p.el)).toContain('已处理 1 / 6 个商品');
    expect(nav.query.job).toBe(importSample.data.id);
    expect(JSON.parse(localStorage.getItem(JOB_KEY)!)).toMatchObject({
      id: importSample.data.id,
      type: 'import',
    });

    await wait();
    expect(api.getBatchJob.mock.calls.length).toBeGreaterThanOrEqual(2);
    expect(text(p.el)).toContain('已处理 1 / 6 个商品');
    finished = true;
    await wait();
    expect(api.getBatchJob).toHaveBeenLastCalledWith(importSample.data.id);
    expect(text(p.el)).toContain('导入完成');
    expect(text(rowOf('香港 A', p.el)!)).toContain('新建成功');
    expect(text(rowOf('导入时失败', p.el)!)).toContain('ZZZ 没有可用汇率');
    const stopped = api.getBatchJob.mock.calls.length;
    await wait();
    expect(api.getBatchJob).toHaveBeenCalledTimes(stopped);
    p.unmount();
  });

  it('后端不收这次预览：留在设置页，原话显示；改了再点能过', async () => {
    const p = await open();
    await toSettings(p.el);
    api.startBatchPreview.mockRejectedValueOnce(
      new ApiFail(
        `上游目录里找不到这些商品：${id(2)}（可能已下架或目录有变），请刷新目录后再选`,
        60_109,
      ),
    );
    await click('开始预览', p.el);
    expect(stepNow(p.el)).toBe('导入设置');
    expect(text(p.el)).toContain('预览没有开始');
    expect(text(p.el)).toContain(
      `上游目录里找不到这些商品：${id(2)}（可能已下架或目录有变），请刷新目录后再选`,
    );
    expect(nav.query.job).toBeUndefined();
    await click('开始预览', p.el);
    expect(stepNow(p.el)).toBe('预览');
    p.unmount();
  });

  it('起导入被后端拒绝：留在预览页，原话显示；连点确认导入只发一次请求', async () => {
    api.startBatchPreview.mockImplementation(async () => previewJob());
    const p = await open();
    await toSettings(p.el);
    await click('开始预览', p.el);
    expect(text(p.el)).toContain('预览完成');

    api.startBatchImport.mockRejectedValueOnce(
      new ApiFail('这个上游正在导入（任务 bi123），等它跑完再导', 60_101),
    );
    importButton().click();
    await tick();
    expect(stepNow(p.el)).toBe('预览');
    expect(text(p.el)).toContain('导入没有开始');
    expect(text(p.el)).toContain(
      '这个上游正在导入（任务 bi123），等它跑完再导',
    );

    // 连点：两次确认都点了「确认导入」，请求还没回来——只发一次
    let release: (j: BatchJob) => void = () => {};
    api.startBatchImport
      .mockReset()
      .mockImplementation(() => new Promise<BatchJob>((r) => (release = r)));
    const answers: Array<(v: string) => void> = [];
    confirm.mockImplementation(
      () => new Promise<string>((r) => answers.push(r)),
    );
    importButton().click();
    importButton().click();
    await tick();
    expect(confirm).toHaveBeenCalledTimes(3);
    for (const answer of answers) answer('confirm');
    await tick();
    expect(api.startBatchImport).toHaveBeenCalledTimes(1);
    // 请求在途时按钮在转圈，再点也不会再问、再发
    importButton().click();
    await tick();
    expect(confirm).toHaveBeenCalledTimes(3);
    expect(api.startBatchImport).toHaveBeenCalledTimes(1);
    api.getBatchJob.mockImplementation(async () => importJob());
    release(importJob(true));
    await tick();
    expect(stepNow(p.el)).toBe('导入结果');
    p.unmount();
  });

  it('取消勾选失败的并重新预览：第二次的入参里没有失败的那个，目录页的勾选也跟着去掉', async () => {
    api.startBatchPreview.mockImplementation(async () => previewJob());
    const p = await open();
    await toSettings(p.el);
    await click('开始预览', p.el);
    await click('取消勾选失败的并重新预览', p.el);
    expect(api.startBatchPreview).toHaveBeenCalledTimes(2);
    expect(
      api.startBatchPreview.mock.calls[1]![0].items.map((i: any) => i.id),
    ).toEqual([id(1), id(3), id(5), id(6)]);
    await click('上一步（改设置）', p.el);
    await click('上一步', p.el);
    expect(text(p.el)).toContain('已选 4 个');
    p.unmount();
  });

  it('设置没改回到设置页：给「回到刚才的预览」，不用重新跑；改了设置就只能重新预览', async () => {
    api.startBatchPreview.mockImplementation(async () => previewJob());
    const p = await open();
    await toSettings(p.el);
    await click('开始预览', p.el);
    await click('上一步（改设置）', p.el);
    expect(stepNow(p.el)).toBe('导入设置');
    await click('回到刚才的预览', p.el);
    expect(stepNow(p.el)).toBe('预览');
    expect(api.startBatchPreview).toHaveBeenCalledTimes(1);

    await click('上一步（改设置）', p.el);
    const radio = [...p.el.querySelectorAll('.ubt-status label.el-radio')].find(
      (l) => text(l).trim() === '草稿',
    )!;
    (radio.querySelector('input') as HTMLInputElement).click();
    await tick();
    expect(button('回到刚才的预览', p.el)).toBeUndefined();
    await click('开始预览', p.el);
    expect(api.startBatchPreview).toHaveBeenCalledTimes(2);
    expect(api.startBatchPreview.mock.calls[1]![0].status).toBe(3);
    p.unmount();
  });

  it('取不到进度：连续 5 次停下来，提示并给「再试」；再试取到了接着走', async () => {
    const p = await open();
    await toSettings(p.el);
    api.getBatchJob.mockRejectedValue(new Error('网络连接失败，请检查网络'));
    await click('开始预览', p.el);
    await wait(250);
    expect(api.getBatchJob).toHaveBeenCalledTimes(5);
    expect(text(p.el)).toContain('暂时取不到预览的进度，已停止自动刷新');
    expect(text(p.el)).toContain('网络连接失败，请检查网络');
    await wait();
    expect(api.getBatchJob).toHaveBeenCalledTimes(5);

    api.getBatchJob.mockReset().mockImplementation(async () => previewJob());
    await click('再试', p.el);
    expect(text(p.el)).not.toContain('已停止自动刷新');
    expect(text(p.el)).toContain('预览完成');
    p.unmount();
  });

  it('任务已经不存在（后端重启了）：马上停，不重试，照后端的原话', async () => {
    const p = await open();
    await toSettings(p.el);
    api.getBatchJob.mockRejectedValue(
      new ApiFail(
        '任务不存在或已过期（任务跑完后只保留 2 小时，服务重启后也会清空）',
        60_104,
      ),
    );
    await click('开始预览', p.el);
    await wait();
    expect(api.getBatchJob).toHaveBeenCalledTimes(1);
    expect(text(p.el)).toContain(
      '任务不存在或已过期（任务跑完后只保留 2 小时，服务重启后也会清空）',
    );
    expect(button('再试', p.el)).toBeUndefined();
    p.unmount();
  });

  it('刷新页面（地址上带 ?job=）：直接回到那次预览，目录、勾选、设置都还原', async () => {
    nav.query = { job: previewSample.data.id };
    const p = await open();
    expect(api.getBatchJob).toHaveBeenCalledWith(previewSample.data.id);
    expect(stepNow(p.el)).toBe('预览');
    expect(text(p.el)).toContain('预览完成');
    // 上游按任务里记的来（样例是插件的全局配置：接入点 id 0，带插件名）
    expect(api.getBatchCatalog).toHaveBeenCalledWith(
      expect.objectContaining({
        endpoint_id: 0,
        plugin: previewSample.data.source.plugin,
      }),
      false,
    );
    // 预览里把分类 id 写成名字
    expect(text(p.el)).toContain('挂在「云服务器」下');

    await click('上一步（改设置）', p.el);
    expect(stepNow(p.el)).toBe('导入设置');
    // 当时的加价规则：比例加价 50
    const value = p.el.querySelector(
      '.ubt-markup .el-input-group input',
    ) as HTMLInputElement;
    expect(value.value).toBe('50');
    // 物理服务器当时选的是新建资源类型
    expect(
      text(
        p.el.querySelector('[data-kind="dedicated"] .el-radio.is-checked')!,
      ).trim(),
    ).toBe('新建资源类型');
    expect(button('回到刚才的预览', p.el)).toBeDefined();
    await click('上一步', p.el);
    expect(text(p.el)).toContain('已选 5 个');
    expect(text(rowOf('十堰 E5', p.el)!)).toContain('上游叫「十堰物理机」');
    p.unmount();
  });

  it('刷新页面时任务已经不在了：提示后端的原话，从头开始，地址上的 ?job= 去掉', async () => {
    nav.query = { job: 'bp-gone' };
    api.getBatchJob.mockRejectedValue(
      new ApiFail(
        '任务不存在或已过期（任务跑完后只保留 2 小时，服务重启后也会清空）',
        60_104,
      ),
    );
    const p = await open();
    expect(kit.warning).toHaveBeenCalledWith(
      '任务不存在或已过期（任务跑完后只保留 2 小时，服务重启后也会清空）',
    );
    expect(stepNow(p.el)).toBe('选接入点');
    expect(nav.query.job).toBeUndefined();
    expect(localStorage.getItem(JOB_KEY)).toBeNull();
    p.unmount();
  });

  it('关掉再打开（这台浏览器记着一个跑完的任务）：先问要不要接着看；「接着看」回到结果，连那次预览一起取回来', async () => {
    localStorage.setItem(
      JOB_KEY,
      JSON.stringify({
        at: Date.now(),
        id: importSample.data.id,
        source: 'BI 上游 · 全局配置',
        type: 'import',
      }),
    );
    api.getBatchJob.mockImplementation(async (jid: string) =>
      jid === importSample.data.id ? importJob() : previewJob(),
    );
    const p = await open();
    expect(stepNow(p.el)).toBe('选接入点');
    expect(text(p.el)).toContain(
      '上次在这台浏览器上做的导入（BI 上游 · 全局配置）还查得到',
    );
    await click('接着看', p.el);
    expect(stepNow(p.el)).toBe('导入结果');
    expect(text(p.el)).toContain('导入完成');
    expect(api.getBatchJob).toHaveBeenCalledWith(previewSample.data.id);
    expect(nav.query.job).toBe(importSample.data.id);
    p.unmount();
  });

  it('「不用了」：不再问，从头开始', async () => {
    localStorage.setItem(
      JOB_KEY,
      JSON.stringify({
        at: Date.now(),
        id: previewSample.data.id,
        source: 'x',
        type: 'preview',
      }),
    );
    const p = await open();
    expect(text(p.el)).toContain('上次在这台浏览器上做的预览');
    await click('不用了', p.el);
    expect(text(p.el)).not.toContain('上次在这台浏览器上做的预览');
    expect(localStorage.getItem(JOB_KEY)).toBeNull();
    expect(stepNow(p.el)).toBe('选接入点');
    p.unmount();
  });

  it('关掉再打开时任务还在跑：不问，直接接着显示进度并轮询到跑完', async () => {
    localStorage.setItem(
      JOB_KEY,
      JSON.stringify({
        at: Date.now(),
        id: importSample.data.id,
        source: 'x',
        type: 'import',
      }),
    );
    let finished = false;
    api.getBatchJob.mockImplementation(async (jid: string) => {
      if (jid !== importSample.data.id) return previewJob();
      return finished ? importJob() : importJob(true);
    });
    const p = await open();
    expect(stepNow(p.el)).toBe('导入结果');
    expect(text(p.el)).toContain('已处理 1 / 6 个商品');
    expect(text(p.el)).not.toContain('上次在这台浏览器上做的导入');
    finished = true;
    await wait();
    expect(text(p.el)).toContain('导入完成');
    p.unmount();
  });

  it('这台浏览器记着的任务已经不在了：悄悄忘掉，不打扰', async () => {
    localStorage.setItem(
      JOB_KEY,
      JSON.stringify({
        at: Date.now(),
        id: 'bp-old',
        source: 'x',
        type: 'preview',
      }),
    );
    api.getBatchJob.mockRejectedValue(
      new ApiFail('任务不存在或已过期', 60_104),
    );
    const p = await open();
    expect(kit.warning).not.toHaveBeenCalled();
    expect(localStorage.getItem(JOB_KEY)).toBeNull();
    expect(stepNow(p.el)).toBe('选接入点');
    p.unmount();
  });

  it('回去换一个上游：上一个上游的勾选不带过来', async () => {
    api.listBatchEndpoints.mockResolvedValue([EP, EP2]);
    const p = await open();
    (p.el.querySelector('.ubs-item') as HTMLElement).click();
    await tick();
    await click('读取上游目录', p.el);
    checkboxIn(p.el.querySelector('.ubc-group') as HTMLElement)!.click();
    await tick();
    expect(text(p.el)).toContain('已选 5 个');
    await click('上一步', p.el);
    // 没换上游：回来勾选还在
    await click('读取上游目录', p.el);
    expect(text(p.el)).toContain('已选 5 个');
    await click('上一步', p.el);
    (p.el.querySelectorAll('.ubs-item')[1] as HTMLElement).click();
    await tick();
    await click('读取上游目录', p.el);
    expect(api.getBatchCatalog).toHaveBeenLastCalledWith(
      expect.objectContaining({ endpoint_id: 0, plugin: 'mofang_finance' }),
      false,
    );
    expect(text(p.el)).toContain('已选 0 个');
    p.unmount();
  });

  it('换了一步回到页面顶上（外壳里滚动的内容区和整个窗口都回顶）；同一步里刷新目录不动滚动位置', async () => {
    const toTop = vi.spyOn(window, 'scrollTo').mockImplementation(() => {});
    const p = await open();
    // 外壳里滚动的那一层（这里是挂页面的那个 div）先滚到半中间，再点最底下的按钮换到下一步
    p.el.scrollTop = 600;
    await click('读取上游目录', p.el);
    expect(stepNow(p.el)).toBe('勾选商品');
    expect(p.el.scrollTop).toBe(0);
    expect(toTop).toHaveBeenLastCalledWith({ top: 0 });

    // 同一步里的操作（刷新目录、勾选）不回顶：管理员可能正看着下面的商品
    checkboxIn(p.el.querySelector('.ubc-group') as HTMLElement)!.click();
    await tick();
    p.el.scrollTop = 450;
    const calls = toTop.mock.calls.length;
    await click('刷新目录', p.el);
    expect(p.el.scrollTop).toBe(450);
    expect(toTop).toHaveBeenCalledTimes(calls);

    await click('下一步：设置', p.el);
    expect(stepNow(p.el)).toBe('导入设置');
    expect(p.el.scrollTop).toBe(0);
    expect(toTop).toHaveBeenCalledTimes(calls + 1);
    p.unmount();
    toTop.mockRestore();
  });

  it('读目录失败：留在选接入点，上游的原话显示；刷新目录失败：提示原话，原来的目录还在', async () => {
    api.getBatchCatalog.mockRejectedValueOnce(
      new ApiFail('登录上游失败：账号或密码错误', 60_109),
    );
    const p = await open();
    await click('读取上游目录', p.el);
    expect(stepNow(p.el)).toBe('选接入点');
    expect(text(p.el)).toContain('读取上游目录失败');
    expect(text(p.el)).toContain('登录上游失败：账号或密码错误');
    await click('读取上游目录', p.el);
    expect(stepNow(p.el)).toBe('勾选商品');

    api.getBatchCatalog.mockRejectedValueOnce(
      new ApiFail('上游返回 502', 60_109),
    );
    await click('刷新目录', p.el);
    expect(api.getBatchCatalog).toHaveBeenLastCalledWith(
      expect.objectContaining({ endpoint_id: 3 }),
      true,
    );
    expect(kit.error).toHaveBeenCalledWith('上游返回 502');
    expect(text(p.el)).toContain('香港 A');
    p.unmount();
  });

  it('再导一批：回到目录、重新取目录、勾选清空、地址上的 ?job= 去掉；去商品列表带上新建的分类', async () => {
    nav.query = { job: importSample.data.id };
    api.getBatchJob.mockImplementation(async (jid: string) =>
      jid === importSample.data.id ? importJob() : previewJob(),
    );
    const p = await open();
    expect(stepNow(p.el)).toBe('导入结果');
    await click('去商品列表', p.el);
    // 样例里新建了两个分类：不带筛选
    expect(nav.push).toHaveBeenCalledWith({
      path: '/catalog/products',
      query: {},
    });
    const before = api.getBatchCatalog.mock.calls.length;
    await click('再导一批', p.el);
    expect(stepNow(p.el)).toBe('勾选商品');
    expect(api.getBatchCatalog).toHaveBeenCalledTimes(before + 1);
    expect(text(p.el)).toContain('已选 0 个');
    expect(nav.query.job).toBeUndefined();
    expect(localStorage.getItem(JOB_KEY)).toBeNull();
    p.unmount();
  });

  it('没有预览、导入的权限点：对应的按钮点不了；没有分类的查看权限：设置里说明', async () => {
    perms.deny.add('admin:products:upstream-batch:preview:post');
    perms.deny.add('admin:product-categories:get');
    const p = await open();
    await toSettings(p.el);
    expect(api.listLocalCategories).not.toHaveBeenCalled();
    expect(text(p.el)).toContain(
      '读不到本站的分类列表（没有「分类与资源类型」的查看权限）',
    );
    expect(button('开始预览', p.el)).toBeUndefined();
    expect(text(p.el)).toContain('没有「商品-批量导入预览」的权限');
    p.unmount();

    perms.deny.clear();
    perms.deny.add('admin:products:upstream-batch:import:post');
    nav.query = { job: previewSample.data.id };
    const q = await open();
    expect(importButton().disabled).toBe(true);
    expect(text(q.el)).toContain('没有「商品-批量导入」的权限');
    q.unmount();
  });
});
