import { beforeEach, describe, expect, it, vi } from 'vitest';

import { forgetRecharge, recallRecharge, rememberRecharge } from './pay-return';

/**
 * 整页跳去付款（支付宝网页支付、微信 H5、易支付）之前记下那一笔充值，付完跳回充值页时按它查到账。
 * 记在浏览器本地（localStorage）：付完有的浏览器是在新的标签页里打开回跳地址的，按标签页记的话就找不到了。
 */
const KEY = 'smart_recharge_pending';
const ONE = { amount: '100.00', method: 'alipay', paymentNo: 'RCG1' };

describe('记下、取回、忘掉跳去付款的那一笔充值', () => {
  beforeEach(() => {
    localStorage.clear();
  });

  it('记下以后取得回来：金额、支付方式、支付单号', () => {
    rememberRecharge(ONE);
    expect(recallRecharge()).toEqual(ONE);
    // 取回来不等于用完：页面查到结果（或者客户说不用查了）才忘掉，中间刷新页面还接着查
    expect(recallRecharge()).toEqual(ONE);
  });

  it('再记一笔盖掉上一笔；忘掉以后取不回来', () => {
    rememberRecharge(ONE);
    rememberRecharge({ ...ONE, paymentNo: 'RCG2' });
    expect(recallRecharge()?.paymentNo).toBe('RCG2');
    forgetRecharge();
    expect(recallRecharge()).toBeNull();
    expect(localStorage.getItem(KEY)).toBeNull();
  });

  it('只管 30 分钟：过了就当没有，顺手删掉', () => {
    const t0 = 1_800_000_000_000;
    rememberRecharge(ONE, t0);
    expect(recallRecharge(t0 + 29 * 60 * 1000)).toEqual(ONE);
    expect(recallRecharge(t0 + 31 * 60 * 1000)).toBeNull();
    expect(localStorage.getItem(KEY)).toBeNull();
  });

  it('没有支付单号的不记（没有东西可查）', () => {
    rememberRecharge({ ...ONE, paymentNo: '' });
    expect(localStorage.getItem(KEY)).toBeNull();
    expect(recallRecharge()).toBeNull();
  });

  it('存的东西不像样（被改过、是别的版本留下的）：当没有，删掉', () => {
    for (const raw of [
      'not json',
      '{}',
      '[]',
      'null',
      JSON.stringify({ ...ONE, at: 'yesterday' }),
      JSON.stringify({ amount: '100.00', at: Date.now(), method: 'alipay' }),
      JSON.stringify({ ...ONE, at: Date.now() + 3_600_000 }),
    ]) {
      localStorage.setItem(KEY, raw);
      expect(recallRecharge()).toBeNull();
      expect(localStorage.getItem(KEY)).toBeNull();
    }
  });

  it('浏览器不让用本地存储：不报错，只是记不住', () => {
    const boom = () => {
      throw new Error('denied');
    };
    vi.stubGlobal('localStorage', {
      getItem: boom,
      removeItem: boom,
      setItem: boom,
    });
    try {
      expect(() => rememberRecharge(ONE)).not.toThrow();
      expect(recallRecharge()).toBeNull();
      expect(() => forgetRecharge()).not.toThrow();
    } finally {
      vi.unstubAllGlobals();
    }
  });
});
