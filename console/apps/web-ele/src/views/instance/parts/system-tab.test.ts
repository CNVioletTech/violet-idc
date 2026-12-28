import { createApp, h, nextTick } from 'vue';

import { afterEach, describe, expect, it, vi } from 'vitest';

/**
 * 系统页签在救援中（#110 B2，电源态 rescue）：重装停用并写原因，「进入救援」停用，「退出救援」能点；
 * 不在救援中时「退出救援」停用（S8）。重装提示不打「数据盘不受影响」的包票、不劝人先建快照（webc1-17，原来的 S2 作废）。
 */
const h0 = vi.hoisted(() => ({ rescue: vi.fn() }));
vi.mock('element-plus', async (orig) => ({
  ...(await orig<any>()),
  ElMessage: { success: vi.fn(), warning: vi.fn() },
  ElMessageBox: { alert: vi.fn(), confirm: async () => 'confirm' },
}));
vi.mock('#/api/instance', () => ({
  attachIso: vi.fn(),
  detachIso: vi.fn(),
  listIsos: async () => ({ current: '', list: [] }),
  listOsImages: async () => [
    { id: 'd12', name: 'Debian 12 x64', os: 'debian' },
    { id: 'u24', name: 'Ubuntu 24.04 x64', os: 'ubuntu' },
  ],
  reinstall: vi.fn(),
  rescue: (...a: unknown[]) => h0.rescue(...a),
}));

const { default: SystemTab } = await import('./system-tab.vue');

const text = (el: Element | null) =>
  (el?.textContent || '').replaceAll(/\s+/g, ' ').trim();
const tick = async () => {
  for (let i = 0; i < 6; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 10));
};

let unmount: (() => void) | null = null;
async function mount(rescuing: boolean, caps: object = {}) {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({
    render: () =>
      h(SystemTab, {
        caps: { reinstall: true, rescue: true, ...caps },
        id: 7,
        name: 'web-01',
        osName: 'Debian 12',
        rescuing,
      } as any),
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
afterEach(() => {
  unmount?.();
  unmount = null;
  h0.rescue.mockReset();
});
const btn = (el: Element, name: string) =>
  [...el.querySelectorAll<HTMLButtonElement>('button')].find(
    (b) => text(b) === name,
  )!;

describe('系统页签：救援中（B2）', () => {
  it('救援中：重装停用并写原因；进入救援停用，退出救援能点', async () => {
    const el = await mount(true);
    // 默认已经选中当前系统那一族的版本：停用不是因为没选
    expect(el.querySelector('.sy-versions button.on')).not.toBeNull();
    const re = btn(el, '重装系统');
    expect(re.disabled).toBe(true);
    expect(re.title).toBe('救援中，先退出救援');
    expect(text(el)).toContain('救援中，先退出救援：在救援系统里不能重装');
    expect(btn(el, '进入救援系统').disabled).toBe(true);
    const exit = btn(el, '退出救援系统');
    expect(exit.disabled).toBe(false);
    exit.click();
    await tick();
    expect(h0.rescue).toHaveBeenCalledWith(7, 'exit');
  });

  it('不在救援中：能进入救援；退出救援停用，写「当前不在救援系统中」（S8）', async () => {
    const el = await mount(false);
    expect(btn(el, '重装系统').disabled).toBe(false);
    expect(btn(el, '进入救援系统').disabled).toBe(false);
    const exit = btn(el, '退出救援系统');
    expect(exit.disabled).toBe(true);
    expect(exit.title).toBe('当前不在救援系统中');
    exit.click();
    await tick();
    expect(h0.rescue).not.toHaveBeenCalled();
    expect(text(el)).not.toContain('救援中');
  });

  it('重装提示：不管能不能建快照，都不写「数据盘不受影响」「建议先创建快照」——有的机型重装是整机重建，快照一起删（webc1-17）', async () => {
    const WARN =
      '重装会清空系统盘上的全部数据。部分机型重装时会整机重建，快照也会一起删除；重要数据请先备份到这台机器以外的地方。';
    let el = await mount(false, { snapshot: true });
    expect(text(el.querySelector('.sy-warn'))).toBe(WARN);
    unmount?.();
    el = await mount(false, { snapshot: false });
    expect(text(el.querySelector('.sy-warn'))).toBe(WARN);
  });
});
