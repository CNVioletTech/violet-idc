import { createApp, h, nextTick } from 'vue';

import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 「把已有实例归到线路」弹窗：预览里标出写入后会被终止的实例（跟进后端 971cc1aa，对接说明 8.2）。
 * 弹窗用真的，接口用假数据，二次确认框（ElMessageBox）换成假的好看它问了什么。
 *  - 预览：每台显示保留天数，会被终止的标出来并写原因；汇总里写有几台、后端的那句提示；
 *  - 有会被终止的实例时，确认写入前醒目提示并二次确认，不确认不写入；
 *  - 写入结果里有会被终止的台数时再弹一次；写入回 73151 照旧提示重新预览。
 */
const kit = vi.hoisted(() => ({
  error: vi.fn(),
  success: vi.fn(),
  warning: vi.fn(),
}));
vi.mock('#/admin/kit', () => ({
  hasPermission: () => true,
  KitMessage: kit,
  t: (s: string, p?: Record<string, any>) =>
    s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? '')),
}));
vi.mock('#/api/admin-delivery', () => ({
  listRegions: async () => ({ list: [] }),
}));
vi.mock('#/api/admin-routes', () => ({
  reasonsOf: () => ({ reasons: [], title: '' }),
}));

const item = (id: number, extra: any = {}) => ({
  instance_id: id,
  instance_no: `INS${id}`,
  match: 'line_id=58',
  name: `实例${id}`,
  retain_days: 1,
  route_id: 12,
  route_name: 'CN2',
  set_domain: true,
  status: 1,
  tenant_id: 9,
  terminate_reason: '',
  will_terminate: false,
  zone_id: 47,
  zone_name: '香港一区',
  ...extra,
});
const NOTICE =
  '有 2 台已过期或欠费暂停的实例，归到线路后超过了线路的保留天数：写入后下一轮出账会把它们终止并删除上游机器，不可恢复。请先处理这些实例（续费、或调大线路的保留天数）再写入。';
/** 四台里两台会被终止（过期 3 天、欠费暂停 2 天，目标线路保留 1 天） */
const dangerous = () => ({
  items: [
    item(301),
    item(302, {
      status: 3,
      terminate_reason: '已过期 3 天，超过线路「CN2」的保留天数 1 天',
      will_terminate: true,
    }),
    item(303, {
      status: 2,
      terminate_reason: '欠费暂停 2 天，超过线路「CN2」的保留天数 1 天',
      will_terminate: true,
    }),
    item(304),
  ],
  notices: [NOTICE],
  product_id: 15,
  skipped: [],
  token: 'tok-1',
  will_terminate_count: 2,
});
const safe = () => ({
  items: [item(301), item(304)],
  notices: [],
  product_id: 15,
  skipped: [],
  token: 'tok-2',
  will_terminate_count: 0,
});
const tools = {
  applyAssign: vi.fn(
    async (..._a: any[]): Promise<any> => ({
      assigned: 4,
      domain_filled: 4,
      will_terminate: 2,
    }),
  ),
  applyFromSpecs: vi.fn(),
  previewAssign: vi.fn(async (..._a: any[]): Promise<any> => dangerous()),
  previewFromSpecs: vi.fn(),
  ROUTE_TOOL_CODE: { noSpecs: 73_150, nothing: 73_152, stale: 73_151 },
};
vi.mock('#/api/admin-route-tools', () => tools);

const confirm = vi.fn(async (..._a: any[]): Promise<any> => 'confirm');
const alert = vi.fn(async (..._a: any[]): Promise<any> => 'confirm');
vi.mock('element-plus', async (orig) => {
  const m: any = await orig();
  return { ...m, ElMessageBox: { ...m.ElMessageBox, alert, confirm } };
});

// 小工具只在商业版：开源导出时 route-tools.vue 整份删掉（edition-strip.ts 的 COMMERCIAL_EXPORT_EXCLUDE）。
// 和可售范围页签一样按 glob 取它，文件不在时这一组用例跳过，开源仓库里单测照样过
const found = import.meta.glob('./route-tools.vue');
const RouteTools = found['./route-tools.vue']
  ? ((await found['./route-tools.vue']()) as any).default
  : null;

const tick = async () => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 30));
};
const text = () => (document.body.textContent || '').replaceAll(/\s+/g, ' ');
const button = (label: RegExp | string) =>
  [...document.body.querySelectorAll('button')].find((b) => {
    const s = (b.textContent || '').replaceAll(/\s+/g, ' ').trim();
    return (
      !b.disabled && (typeof label === 'string' ? s === label : label.test(s))
    );
  }) as HTMLButtonElement | undefined;

/** 挂上小工具，打开「把已有实例归到线路」并预览 */
async function openAndPreview() {
  const el = document.createElement('div');
  document.body.append(el);
  const changed = vi.fn();
  const app = createApp({
    render: () =>
      h(RouteTools, {
        onChanged: changed,
        product: { id: 15, mode: 'v10_line', name: '香港 V10' },
        selected: [{ id: 12, name: 'CN2', zone_id: 47, zone_name: '香港一区' }],
      }),
  });
  app.mount(el);
  await tick();
  button('把已有实例归到线路')!.click();
  await tick();
  button('预览')!.click();
  await tick();
  return {
    changed,
    unmount() {
      app.unmount();
      el.remove();
    },
  };
}
/** 预览表格里某台实例那一行 */
const rowOf = (name: string) =>
  [...document.body.querySelectorAll('.el-table__body tr')].find((tr) =>
    (tr.textContent || '').includes(name),
  ) as HTMLElement;

describe.skipIf(!RouteTools)(
  '把已有实例归到线路：标出写入后会被终止的实例',
  () => {
    beforeEach(() => {
      document.body.innerHTML = '';
      confirm.mockReset();
      confirm.mockResolvedValue('confirm');
      alert.mockReset();
      alert.mockResolvedValue('confirm');
      kit.success.mockClear();
      tools.previewAssign.mockReset();
      tools.previewAssign.mockResolvedValue(dangerous());
      tools.applyAssign.mockReset();
      tools.applyAssign.mockResolvedValue({
        assigned: 4,
        domain_filled: 4,
        will_terminate: 2,
      });
    });

    it('预览：会被终止的实例逐台标出、写原因和保留天数，汇总醒目地写有几台', async () => {
      const d = await openAndPreview();
      // 汇总：醒目的错误样式，写台数、不可恢复，和后端给的那句提示
      const sum = document.body.querySelector('.rtool-danger') as HTMLElement;
      expect(sum).toBeTruthy();
      expect(sum.classList.contains('el-alert--error')).toBe(true);
      expect(sum.textContent).toContain('2 台');
      expect(sum.textContent).toContain('不可恢复');
      expect(sum.textContent).toContain(NOTICE);
      // 逐台：会被终止的两台标出来、写原因；另两台只写保留天数
      const bad = rowOf('实例302');
      expect(bad.classList.contains('rtool-row--danger')).toBe(true);
      expect(bad.textContent).toContain('会被终止');
      expect(bad.textContent).toContain(
        '已过期 3 天，超过线路「CN2」的保留天数 1 天',
      );
      expect(rowOf('实例303').textContent).toContain(
        '欠费暂停 2 天，超过线路「CN2」的保留天数 1 天',
      );
      const good = rowOf('实例301');
      expect(good.classList.contains('rtool-row--danger')).toBe(false);
      expect(good.textContent).not.toContain('会被终止');
      expect(good.textContent).toContain('保留 1 天');
      // 确认按钮上也写明
      expect(button(/确认归 4 台/)!.textContent).toContain('2 台会被终止');
      d.unmount();
    });

    it('有会被终止的实例：确认写入前二次确认，写明不可恢复；不确认不写入', async () => {
      const d = await openAndPreview();
      confirm.mockRejectedValueOnce('cancel');
      button(/确认归 4 台/)!.click();
      await tick();
      expect(confirm).toHaveBeenCalledTimes(1);
      const asked = String(confirm.mock.calls[0]![0]);
      expect(asked).toContain('2 台');
      expect(asked).toContain('下一轮出账');
      expect(asked).toContain('不可恢复');
      expect(tools.applyAssign).not.toHaveBeenCalled();
      // 预览还在，可以再点
      expect(rowOf('实例302')).toBeTruthy();

      button(/确认归 4 台/)!.click();
      await tick();
      expect(confirm).toHaveBeenCalledTimes(2);
      expect(tools.applyAssign).toHaveBeenCalledWith({
        product_id: 15,
        route_id: 0,
        token: 'tok-1',
      });
      d.unmount();
    });

    it('写入结果里有会被终止的台数：再醒目地说一次', async () => {
      const d = await openAndPreview();
      button(/确认归 4 台/)!.click();
      await tick();
      expect(kit.success).toHaveBeenCalledTimes(1);
      expect(alert).toHaveBeenCalledTimes(1);
      const said = String(alert.mock.calls[0]![0]);
      expect(said).toContain('2 台');
      expect(said).toContain('不可恢复');
      expect(alert.mock.calls[0]![2]).toMatchObject({ type: 'error' });
      expect(d.changed).toHaveBeenCalledTimes(1);
      d.unmount();
    });

    it('没有会被终止的实例：没有醒目提示、不二次确认，直接写入（和原来一样）', async () => {
      tools.previewAssign.mockResolvedValue(safe());
      tools.applyAssign.mockResolvedValue({ assigned: 2, domain_filled: 2 });
      const d = await openAndPreview();
      expect(document.body.querySelector('.rtool-danger')).toBeFalsy();
      expect(text()).not.toContain('会被终止');
      button('确认归 2 台')!.click();
      await tick();
      expect(confirm).not.toHaveBeenCalled();
      expect(tools.applyAssign).toHaveBeenCalledTimes(1);
      expect(alert).not.toHaveBeenCalled();
      expect(kit.success).toHaveBeenCalledTimes(1);
      d.unmount();
    });

    it('老后端的预览没有这些字段：照原来的样子显示、直接写入', async () => {
      const old: any = safe();
      delete old.notices;
      delete old.will_terminate_count;
      for (const it of old.items) {
        delete it.retain_days;
        delete it.terminate_reason;
        delete it.will_terminate;
      }
      tools.previewAssign.mockResolvedValue(old);
      tools.applyAssign.mockResolvedValue({ assigned: 2, domain_filled: 2 });
      const d = await openAndPreview();
      expect(document.body.querySelector('.rtool-danger')).toBeFalsy();
      expect(rowOf('实例301').textContent).not.toContain('保留');
      button('确认归 2 台')!.click();
      await tick();
      expect(confirm).not.toHaveBeenCalled();
      expect(tools.applyAssign).toHaveBeenCalledTimes(1);
      d.unmount();
    });

    it('预览后有实例跨过了保留期，写入回 73151：照旧提示重新预览', async () => {
      tools.applyAssign.mockRejectedValue(
        Object.assign(new Error('预览之后数据变了，请重新预览'), {
          code: 73_151,
        }),
      );
      const d = await openAndPreview();
      button(/确认归 4 台/)!.click();
      await tick();
      expect(text()).toContain('预览之后数据变了');
      expect(text()).toContain('请重新预览');
      // 预览清掉了：要重新预览才能再确认
      expect(document.body.querySelector('.el-table__body tr')).toBeFalsy();
      expect(button(/确认归/)).toBeFalsy();
      expect(alert).not.toHaveBeenCalled();
      d.unmount();
    });
  },
);
