import { createApp, h, nextTick } from 'vue';

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 快照与备份页签（#110 B1，接口约定「B1 快照 / 备份」）：
 *  - 列表多 disk（磁盘名，老魔方财务有）、can_create / create_hint（拿不到磁盘 id 时不能建）；
 *  - 上游给了磁盘名才多一列「磁盘」；不能建时「创建」按钮置灰、写原因，列表 / 回滚 / 删除照常；
 *  - 创建快照带「说明」（description）；caps.backup_note 时创建备份带「备注」（note）。
 */
const h0 = vi.hoisted(() => ({
  backups: {} as any,
  confirm: vi.fn(),
  createBackup: vi.fn(),
  createSnapshot: vi.fn(),
  message: { error: vi.fn(), success: vi.fn(), warning: vi.fn() },
  prompt: vi.fn(),
  rollbackSnapshot: vi.fn(),
  snaps: {} as any,
}));

vi.mock('element-plus', async (orig) => ({
  ...(await orig<any>()),
  ElMessage: h0.message,
  ElMessageBox: {
    confirm: (...a: unknown[]) => h0.confirm(...a),
    prompt: (...a: unknown[]) => h0.prompt(...a),
  },
}));
vi.mock('#/api/instance', () => ({
  createBackup: (...a: unknown[]) => h0.createBackup(...a),
  createSnapshot: (...a: unknown[]) => h0.createSnapshot(...a),
  deleteBackup: vi.fn(),
  deleteSnapshot: vi.fn(),
  listBackups: async () => h0.backups,
  listSnapshots: async () => h0.snaps,
  restoreBackup: vi.fn(),
  rollbackSnapshot: (...a: unknown[]) => h0.rollbackSnapshot(...a),
}));

const { default: SnapTab } = await import('./snap-tab.vue');

const text = (el: Element | null) =>
  (el?.textContent || '').replaceAll(/\s+/g, ' ').trim();
const tick = async () => {
  for (let i = 0; i < 6; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 10));
};

const CAPS = { backup: true, backup_note: false, snapshot: true };
const SNAP = {
  created_at: 1_765_195_800,
  description: '升级 nginx 之前',
  disk: 'kvm12469-system',
  name: '8812',
};
const BACKUP = {
  created_at: 1_765_004_580,
  disk: 'kvm12469-system',
  id: '9001',
  note: '无',
  size_bytes: 3_435_973_837,
};
const HINT = '上游没给磁盘信息，暂不能创建快照和备份';

let unmount: (() => void) | null = null;
async function mount(caps: Record<string, boolean> = CAPS) {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({
    render: () => h(SnapTab, { caps, id: 7, name: 'web-01' } as any),
  });
  app.directive('loading', {});
  app.mount(el);
  await tick();
  unmount = () => {
    app.unmount();
    el.remove();
  };
  return el;
}

const block = (el: Element, title: string) =>
  [...el.querySelectorAll('.tb-blk')].find((b) =>
    text(b.querySelector('h3')).startsWith(title),
  )!;
const heads = (b: Element) => [...b.querySelectorAll('th')].map((t) => text(t));
const btn = (root: Document | Element, name: string) =>
  [...root.querySelectorAll<HTMLButtonElement>('button')].find(
    (b) => text(b) === name,
  )!;

beforeEach(() => {
  h0.snaps = { can_create: true, create_hint: '', list: [SNAP] };
  h0.backups = { can_create: true, create_hint: '', list: [BACKUP] };
  h0.confirm.mockReset().mockResolvedValue('confirm');
  h0.prompt.mockReset().mockRejectedValue('cancel');
  h0.createSnapshot.mockReset().mockResolvedValue({});
  h0.createBackup.mockReset().mockResolvedValue({});
  h0.rollbackSnapshot.mockReset().mockResolvedValue({});
});
afterEach(() => {
  unmount?.();
  unmount = null;
  document.body.innerHTML = '';
});

describe('快照与备份：磁盘列、能不能新建（B1）', () => {
  it('上游给了磁盘名：快照、备份都多一列「磁盘」', async () => {
    const el = await mount();
    const s = block(el, '快照');
    expect(heads(s)).toEqual(['名称', '说明', '磁盘', '创建时间', '操作']);
    const cells = [...s.querySelectorAll('tbody td')].map((td) => text(td));
    expect(cells.slice(0, 3)).toEqual([
      '8812',
      '升级 nginx 之前',
      'kvm12469-system',
    ]);
    expect(heads(block(el, '备份'))).toEqual([
      '创建时间',
      '大小',
      '磁盘',
      '备注',
      '操作',
    ]);
  });

  it('没有磁盘名（魔方云 / PVE）：和原来一样没有这一列', async () => {
    h0.snaps = {
      can_create: true,
      create_hint: '',
      list: [{ ...SNAP, disk: undefined }],
    };
    h0.backups = {
      can_create: true,
      create_hint: '',
      list: [{ ...BACKUP, disk: undefined }],
    };
    const el = await mount();
    expect(heads(block(el, '快照'))).not.toContain('磁盘');
    expect(heads(block(el, '备份'))).not.toContain('磁盘');
  });

  it('拿不到磁盘 id（不能新建）：创建按钮置灰、写原因；回滚照常', async () => {
    h0.snaps = { can_create: false, create_hint: HINT, list: [SNAP] };
    h0.backups = { can_create: false, create_hint: HINT, list: [BACKUP] };
    const el = await mount();
    for (const [title, name] of [
      ['快照', '创建快照'],
      ['备份', '创建备份'],
    ] as const) {
      const b = block(el, title);
      expect(btn(b, name).disabled).toBe(true);
      expect(btn(b, name).title).toBe(HINT);
      expect(text(b.querySelector('.sb-hint'))).toBe(HINT);
    }
    btn(block(el, '快照'), '回滚').click();
    await tick();
    expect(h0.rollbackSnapshot).toHaveBeenCalledWith(7, '8812');
  });

  it('能新建（含老后端不回 can_create）：按钮可点，不写原因', async () => {
    h0.snaps = { list: [SNAP] };
    const el = await mount();
    expect(btn(block(el, '快照'), '创建快照').disabled).toBe(false);
    expect(el.querySelector('.sb-hint')).toBeNull();
  });
});

describe('创建快照带说明、创建备份带备注（B1）', () => {
  async function openSnapDialog() {
    const el = await mount();
    btn(block(el, '快照'), '创建快照').click();
    await tick();
    const form = document.querySelector<HTMLFormElement>('form.sb')!;
    const [name, desc] = [...form.querySelectorAll('input')];
    return { desc: desc!, form, name: name! };
  }
  const type = (i: HTMLInputElement, v: string) => {
    i.value = v;
    i.dispatchEvent(new Event('input'));
  };

  it('快照：填名称和说明，一起提交', async () => {
    const { desc, form, name } = await openSnapDialog();
    type(name, 'before-upgrade');
    type(desc, '  升级 nginx 之前 ');
    form.dispatchEvent(new Event('submit'));
    await tick();
    expect(h0.createSnapshot).toHaveBeenCalledWith(
      7,
      'before-upgrade',
      '升级 nginx 之前',
    );
  });

  it('快照：名字不合规不提交，说明可以不填', async () => {
    const { form, name } = await openSnapDialog();
    type(name, '1-bad name');
    form.dispatchEvent(new Event('submit'));
    await tick();
    expect(h0.createSnapshot).not.toHaveBeenCalled();
    expect(text(form.querySelector('.sb-err'))).toBe('名字不符合要求');
    type(name, 'ok1');
    form.dispatchEvent(new Event('submit'));
    await tick();
    expect(h0.createSnapshot).toHaveBeenCalledWith(7, 'ok1', '');
  });

  it('渠道支持备份备注：弹框里填备注，带给接口', async () => {
    h0.prompt.mockResolvedValue({ value: ' 升级前 ' });
    const el = await mount({ ...CAPS, backup_note: true });
    btn(block(el, '备份'), '创建备份').click();
    await tick();
    const [msg, title, opts] = h0.prompt.mock.calls[0]!;
    expect(title).toBe('创建备份');
    expect(msg).toContain('备注');
    expect(opts.inputValidator('字'.repeat(101))).toBe('备注最多 100 个字');
    expect(opts.inputValidator('字'.repeat(100))).toBe(true);
    expect(h0.createBackup).toHaveBeenCalledWith(7, '升级前');
  });

  it('渠道不支持备份备注：照旧只确认，不带备注', async () => {
    const el = await mount();
    btn(block(el, '备份'), '创建备份').click();
    await tick();
    expect(h0.prompt).not.toHaveBeenCalled();
    expect(h0.confirm).toHaveBeenCalledTimes(1);
    expect(h0.createBackup).toHaveBeenCalledWith(7);
  });
});

describe('快照名规则和后端一致、备份表空值写「—」（S5 / S6）', () => {
  const type = (i: HTMLInputElement, v: string) => {
    i.value = v;
    i.dispatchEvent(new Event('input'));
  };

  it('快照名：字母或数字开头，可用字母数字和 _ . -，最长 64；弹窗文案、限长一致', async () => {
    const el = await mount();
    btn(block(el, '快照'), '创建快照').click();
    await tick();
    const form = document.querySelector<HTMLFormElement>('form.sb')!;
    expect(text(form)).toContain(
      '字母或数字开头，只能用字母、数字、下划线、点和连字符，最长 64 个字符',
    );
    const name = form.querySelector('input')!;
    expect(name.getAttribute('maxlength')).toBe('64');
    for (const bad of ['_x', '.x', '-x', 'a b', 'a'.repeat(65), '快照']) {
      type(name, bad);
      form.dispatchEvent(new Event('submit'));
      await tick();
    }
    expect(h0.createSnapshot).not.toHaveBeenCalled();
    type(name, `1v2.3_rc-${'a'.repeat(55)}`);
    form.dispatchEvent(new Event('submit'));
    await tick();
    expect(h0.createSnapshot).toHaveBeenCalledWith(
      7,
      `1v2.3_rc-${'a'.repeat(55)}`,
      '',
    );
  });

  it('备份表：大小、磁盘、备注没有时都写「—」', async () => {
    h0.backups = {
      can_create: true,
      create_hint: '',
      list: [
        { ...BACKUP, note: '', size_bytes: 0 },
        { ...BACKUP, disk: undefined, id: '9002' },
      ],
    };
    const el = await mount();
    const rows = [...block(el, '备份').querySelectorAll('tbody tr')].map((tr) =>
      [...tr.querySelectorAll('td')].slice(1, 4).map((td) => text(td)),
    );
    // 第二条的备注是上游原样给的「无」（数据，不是占位），照写
    expect(rows).toEqual([
      ['—', 'kvm12469-system', '—'],
      ['3.2 GB', '—', '无'],
    ]);
  });
});

describe('快照表空值也写「—」（走查第二轮，和备份表一致）', () => {
  it('说明为空写「—」，有就照写', async () => {
    h0.snaps = {
      can_create: true,
      create_hint: '',
      list: [
        { ...SNAP, description: '' },
        { ...SNAP, name: '8813' },
      ],
    };
    const el = await mount();
    const rows = [...block(el, '快照').querySelectorAll('tbody tr')].map((tr) =>
      text(tr.querySelectorAll('td')[1]!),
    );
    expect(rows).toEqual(['—', '升级 nginx 之前']);
  });
});
