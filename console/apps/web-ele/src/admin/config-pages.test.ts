import { beforeEach, describe, expect, it, vi } from 'vitest';

import { focusConfigField } from './config-focus';
import { findConfigRow, sysConfigRequired } from './sys-config-form';

/**
 * 配置回到原来的页面改以后，原页面上补的两处：
 *  - 系统配置页：改已有的一行时值可以留空（2.6.0.0 的设置中心能清空，这一页原来不让）；
 *  - 从设置总览点「去修改」带着 ?key= 过来，直接落在那一项上。
 */
describe('系统配置编辑框：哪几项必填', () => {
  it('新建：键、名称、值、类型、说明都必填（后端也这么要求）', () => {
    expect(sysConfigRequired(true)).toEqual({
      description: true,
      key: true,
      title: true,
      type: true,
      value: true,
    });
  });

  it('改已有的一行：值可以留空（留空 = 用默认值，填过以后要能清回去），说明也可以空', () => {
    expect(sysConfigRequired(false)).toEqual({
      description: false,
      key: true,
      title: true,
      type: true,
      value: false,
    });
  });

  it('按 ?key= 找那一行：找得到就是它，没带、找不到都是 undefined', () => {
    const list = [{ key: 'billing.grace_days' }, { key: 'notify.ops_events' }];
    expect(findConfigRow(list, 'notify.ops_events')).toBe(list[1]);
    expect(findConfigRow(list, ' billing.grace_days ')).toBe(list[0]);
    expect(findConfigRow(list, 'nope')).toBeUndefined();
    expect(findConfigRow(list, undefined)).toBeUndefined();
    expect(findConfigRow(undefined, 'x')).toBeUndefined();
  });
});

describe('带着 ?key= 到设置页：那一项滚到眼前、亮一下', () => {
  beforeEach(() => {
    document.body.innerHTML = `
      <div data-cfg-key="site.name">站点名称</div>
      <div data-cfg-key="seo.title">SEO 标题</div>`;
    vi.useFakeTimers();
  });

  it('找到那一项：滚过去、加上高亮，过一会儿自己去掉', () => {
    const el = document.querySelector('[data-cfg-key="seo.title"]') as any;
    el.scrollIntoView = vi.fn();
    expect(focusConfigField('seo.title')).toBe(true);
    expect(el.scrollIntoView).toHaveBeenCalledWith({ block: 'center' });
    expect(el.classList.contains('cfg-focus')).toBe(true);
    expect(
      document
        .querySelector('[data-cfg-key="site.name"]')!
        .classList.contains('cfg-focus'),
    ).toBe(false);
    vi.advanceTimersByTime(3000);
    expect(el.classList.contains('cfg-focus')).toBe(false);
    vi.useRealTimers();
  });

  it('没带键、这一页没有这一项：什么都不做', () => {
    expect(focusConfigField(undefined)).toBe(false);
    expect(focusConfigField('')).toBe(false);
    expect(focusConfigField('auth.login_password')).toBe(false);
    expect(document.querySelector('.cfg-focus')).toBeNull();
    vi.useRealTimers();
  });
});
