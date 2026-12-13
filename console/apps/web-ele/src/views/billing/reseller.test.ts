import { createApp, h, nextTick } from 'vue';

import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 代理商中心页（2026-12 从借用的旧后台页重写成用户端写法）。资格 GET /v1/reseller/my 的 status 决定显示哪一种：
 *  0 申请表（提交走 POST /v1/reseller/apply，交完重新取资格）；1 审核中；3 被驳回（带原因，点「重新申请」回到申请表）；
 *  4 已停用；2 已通过——等级、折扣、编号，另取 GET /v1/reseller/api-keys 列出密钥；取不到资格时写「暂时无法获取」。
 * 只有已通过才去取密钥、才有密钥那一块。创建密钥后弹出只显示一次的 Secret。
 * 页面和接口封装（api/partner.ts）用真的，请求层换成假的。
 */
vi.mock('vue-router', () => ({
  useRoute: () => ({ path: '/billing/reseller', query: {} }),
}));
vi.mock('#/console/lines', () => ({ iconUrl: () => '' }));

let my: any = { status: 0 };
let keys: any[] = [];
const get = vi.fn(async (url: string) => {
  if (url === '/v1/reseller/my') {
    if (my === 'fail') throw new Error('x');
    return my;
  }
  if (url === '/v1/reseller/api-keys') return { list: keys };
  return {};
});
const post = vi.fn(async (url: string) => {
  if (url === '/v1/reseller/api-keys')
    return { key_id: 'ak_new', secret: 'sk_once' };
  return {};
});
vi.mock('#/api/request', () => ({
  apiURL: (p: string) => p,
  requestClient: { delete: vi.fn(), get, post },
}));

const { default: ResellerPage } = await import('./reseller.vue');

const tick = async () => {
  for (let i = 0; i < 6; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 0));
  await nextTick();
};

async function mount() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(ResellerPage) });
  app.directive('loading', {});
  app.mount(el);
  await tick();
  return el;
}

beforeEach(() => {
  document.body.innerHTML = '';
  get.mockClear();
  post.mockClear();
  my = { status: 0 };
  keys = [];
});

describe('代理商中心', () => {
  it('没申请过：出申请表，不取密钥；提交后把四项原样交上去并重新取资格', async () => {
    const el = await mount();
    expect(el.querySelector('.rs-form')).not.toBeNull();
    expect(el.querySelector('.rs-keys')).toBeNull();
    expect(get).not.toHaveBeenCalledWith('/v1/reseller/api-keys');

    const set = (id: string, v: string) => {
      const i = el.querySelector<HTMLInputElement>(id)!;
      i.value = v;
      i.dispatchEvent(new Event('input'));
    };
    set('#rs-company', '某公司');
    set('#rs-contact', '张三');
    set('#rs-phone', '13800000000');
    set('#rs-desc', '做分销');
    my = { status: 1 };
    el.querySelector('form')!.dispatchEvent(new Event('submit'));
    await tick();
    expect(post).toHaveBeenCalledWith('/v1/reseller/apply', {
      company_name: '某公司',
      contact: '张三',
      description: '做分销',
      phone: '13800000000',
    });
    expect(el.textContent).toContain('申请审核中');
    expect(el.querySelector('.rs-form')).toBeNull();
  });

  it('被驳回：写原因，点「重新申请」回到申请表', async () => {
    my = { reject_reason: '资料不全', status: 3 };
    const el = await mount();
    expect(el.textContent).toContain('申请被驳回');
    expect(el.textContent).toContain('资料不全');
    el.querySelector<HTMLButtonElement>('.rs-result button')!.click();
    await tick();
    expect(el.querySelector('.rs-form')).not.toBeNull();
  });

  it('已停用、取不到资格各有各的说法', async () => {
    my = { status: 4 };
    let el = await mount();
    expect(el.textContent).toContain('代理资格已停用');
    document.body.innerHTML = '';
    my = 'fail';
    el = await mount();
    expect(el.textContent).toContain('暂时无法获取代理资格信息');
    expect(el.querySelector('.rs-form')).toBeNull();
  });

  it('已通过：等级、折扣、编号；列出密钥；创建密钥后弹出只显示一次的 Secret', async () => {
    my = {
      discount: '0.85',
      level_name: '金牌',
      reseller_no: 'RS0001',
      status: 2,
    };
    keys = [
      {
        created_at: '2026-12-01T10:00:00+08:00',
        id: 7,
        key_id: 'ak_abc',
        last_used_at: '',
        name: '对接魔方',
        status: 1,
      },
    ];
    const el = await mount();
    expect(el.textContent).toContain('金牌代理');
    expect(el.textContent).toContain('采购享 8.5 折');
    expect(el.textContent).toContain('代理编号 RS0001');
    expect(get).toHaveBeenCalledWith('/v1/reseller/api-keys');
    const row = el.querySelector('.rs-keys tbody tr')!;
    expect(row.textContent).toContain('ak_abc');
    expect(row.textContent).toContain('对接魔方');
    expect(row.textContent).toContain('魔方对接');

    const name = el.querySelector<HTMLInputElement>('.rs-new input')!;
    name.value = '新系统';
    name.dispatchEvent(new Event('input'));
    el.querySelector('.rs-new')!.dispatchEvent(new Event('submit'));
    await tick();
    expect(post).toHaveBeenCalledWith('/v1/reseller/api-keys', {
      name: '新系统',
    });
    expect(document.body.textContent).toContain('密钥创建成功（仅展示一次）');
    const shown = [
      ...document.body.querySelectorAll<HTMLInputElement>(
        '.el-dialog input, .el-dialog textarea',
      ),
    ].map((i) => i.value);
    expect(shown).toEqual(['ak_new', 'sk_once']);
  });

  it('已通过但一把密钥都没有：出空提示', async () => {
    my = { level_name: '银牌', reseller_no: 'RS0002', status: 2 };
    const el = await mount();
    expect(el.querySelector('.rs-keys table')).toBeNull();
    expect(el.textContent).toContain('还没有密钥');
    // 没给折扣就不写折扣那一句
    expect(el.textContent).not.toContain('采购享');
  });
});
