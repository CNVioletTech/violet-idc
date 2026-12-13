import { describe, expect, it, vi } from 'vitest';

vi.mock('#/api/request', () => {
  class ApiError extends Error {
    code: number;
    constructor(message: string, code: number) {
      super(message);
      this.code = code;
    }
  }
  return { ApiError };
});

const { ApiError } = await import('#/api/request');
const {
  canSwitchRoute,
  cartLineWhy,
  changeBlockOf,
  isRouteBlock,
  placeText,
  ROUTE_CHANGE_BLOCK_CODES,
  routeBlockOf,
} = await import('./route-text');

describe('客户控制台的线路提示（console/route-text.ts）', () => {
  it('地域 › 可用区 › 线路；老数据可用区就是地域时只写一次；没有线路时空串', () => {
    expect(
      placeText({
        domain_name: '广州一区',
        region_name: '华南',
        route_name: 'CN2 GIA',
      }),
    ).toBe('华南 › 广州一区 › CN2 GIA');
    expect(
      placeText({
        domain_name: '华南',
        region_name: '华南',
        route_name: 'BGP',
      }),
    ).toBe('华南 › BGP');
    expect(placeText({})).toBe('');
    expect(placeText(null)).toBe('');
  });

  it('续费 / 升级被线路开关拦下：用后端的话 + 说明；别的错误返回 null（照原来提示）', () => {
    const b = routeBlockOf(
      new ApiError('该实例所在的线路已停止续费：线路「CN2 GIA」', 73_140),
    );
    expect(b?.message).toBe('该实例所在的线路已停止续费：线路「CN2 GIA」');
    expect(b?.hint).toContain('联系客服');
    expect(routeBlockOf(new ApiError('余额不足', 60_000))).toBeNull();
    expect(
      routeBlockOf({ code: 73_141, message: '该实例所在的线路已停止升级' })
        ?.code,
    ).toBe(73_141);
  });

  it('升降配被线路拦下的码：下单那一组里会出现的 6 个（含看不到的线路 73131 / 旧后端的 73134），加 73141、73142；73140（续费）、73130、73136 不在里面', () => {
    expect([...ROUTE_CHANGE_BLOCK_CODES].toSorted()).toEqual([
      73_131, 73_132, 73_133, 73_134, 73_135, 73_137, 73_141, 73_142,
    ]);
  });

  it('要换去的线路客户看不到（后端 740f5973 起回 73131，不带线路名）：说明里不透露是哪条线路、为什么', () => {
    const b = changeBlockOf(
      new ApiError('所选线路不在这个商品的可售范围内', 73_131),
      false,
    )!;
    expect(b.message).toBe('所选线路不在这个商品的可售范围内');
    expect(b.hint).toContain('等于换到另一条线路');
    expect(b.hint).toContain('不在这个商品现在可以选的线路里');
    expect(b.hint).toContain('改回原来的值');
    expect(b.hint).not.toMatch(/会员|代理商|不对你开放|停用|停止新购/);
    // 购物车里同一个码：算被线路拦下、能换线路（原来就认）
    expect(isRouteBlock(73_131)).toBe(true);
    expect(canSwitchRoute(73_131)).toBe(true);
    expect(cartLineWhy(73_131)).toBe(
      '这条线路已经不卖这个商品了，请换一条线路',
    );
  });

  it('升降配被拦：没归线路的老实例说明「等于换线路」和目标线路为什么不行；已归线路的照原来的说明', () => {
    const e = new ApiError('所选线路已停止新购：线路「香港 BGP」', 73_133);
    const un = changeBlockOf(e, false)!;
    expect(un.code).toBe(73_133);
    expect(un.message).toBe('所选线路已停止新购：线路「香港 BGP」');
    expect(un.hint).toContain('等于换到另一条线路');
    expect(un.hint).toContain('要换去的这条线路已停止新购');
    expect(un.hint).toContain('改回原来的值');
    // 73141 对没归线路的实例指的是目标线路
    expect(
      changeBlockOf(new ApiError('该实例所在的线路已停止升级', 73_141), false)
        ?.hint,
    ).toContain('要换去的这条线路暂停了升级');
    // 已归线路：说的是实例所在的线路，和原来一样
    const on = changeBlockOf(
      new ApiError('该实例所在的线路已停止升级：线路「CN2」', 73_141),
      true,
    )!;
    expect(on.hint).toBe(routeBlockOf(new ApiError('x', 73_141))!.hint);
    expect(on.hint).not.toContain('等于换到另一条线路');
    // 每个码都有说明，没有漏写成 undefined
    for (const code of ROUTE_CHANGE_BLOCK_CODES) {
      for (const assigned of [true, false]) {
        const b = changeBlockOf({ code, message: 'm' }, assigned)!;
        expect(b.hint).not.toContain('undefined');
        expect(b.hint.length).toBeGreaterThan(10);
      }
    }
    // 不是线路的码、续费的码：不归升降配弹窗管，照原来由请求层提示
    expect(changeBlockOf(new ApiError('余额不足', 40_010), false)).toBeNull();
    expect(changeBlockOf(new ApiError('x', 73_140), true)).toBeNull();
    expect(changeBlockOf(new ApiError('x', 73_136), false)).toBeNull();
  });

  it('购物车：线路的错误码才算被线路拦下；商品暂时不能下单（73137）不让换线路', () => {
    expect(isRouteBlock(73_133)).toBe(true);
    expect(isRouteBlock(72_020)).toBe(false);
    expect(canSwitchRoute(73_133)).toBe(true);
    expect(canSwitchRoute(73_137)).toBe(false);
  });

  it('车行不能买的原因：线路的码照旧；60724 是记下的可用区不存在了（删掉重加，不算线路拦下、不给换线路）', () => {
    expect(cartLineWhy(73_133)).toBe('这条线路已停止新购，请换一条线路');
    expect(cartLineWhy(60_724)).toContain('可用区已经不存在');
    expect(cartLineWhy(60_724)).toContain('移出购物车');
    expect(isRouteBlock(60_724)).toBe(false);
    expect(canSwitchRoute(60_724)).toBe(false);
    // 别的原因（商品下架、计价失败……）没有码：不写原因，和原来一样
    expect(cartLineWhy()).toBe('');
    expect(cartLineWhy(0)).toBe('');
    expect(cartLineWhy(60_107)).toBe('');
  });
});

describe('线路拦续费 / 变配的说明，写法可以换（用户端传 t，后台不传）', () => {
  const say = (text: string, params?: Record<string, unknown>) =>
    params ? `EN(${text.slice(0, 6)}…|${String(params.why)})` : `EN(${text})`;

  it('续费被拦：说明过这个函数，后端那句原样', () => {
    const b = routeBlockOf(new ApiError('线路已停止续费', 73_140), say);
    expect(b?.hint.startsWith('EN(这条线路暂停了续费')).toBe(true);
    expect(b?.message).toBe('线路已停止续费');
  });

  it('没归线路的老实例变配被拦：整句带 {why}，原因单独过一遍', () => {
    const b = changeBlockOf(new ApiError('x', 73_132), false, say);
    expect(b?.hint).toBe('EN(这台实例是在…|EN(要换去的这条线路已停用))');
  });

  it('不传时是中文原文', () => {
    expect(routeBlockOf(new ApiError('x', 73_140))?.hint).toContain(
      '这条线路暂停了续费',
    );
  });
});
