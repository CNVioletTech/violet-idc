import type { Router } from 'vue-router';

import { useTabbarStore } from '@vben/stores';

import { createPinia, setActivePinia } from 'pinia';
import { beforeEach, describe, expect, it } from 'vitest';

import { claimTabs, retitleTabs } from './tab-cache';

const titles: Record<string, Record<string, string>> = {
  '/billing/bills': { title: 'Bills' },
  '/vm/overview': { newTabTitle: 'Servers · Overview', title: 'Overview' },
  '/vm/instances/7': { title: 'Instance' },
};
const router = {
  resolve: (path: string) => {
    if (!titles[path]) throw new Error('no route');
    return { meta: titles[path] };
  },
} as unknown as Router;

describe('刷新后把恢复出来的页签标题对一遍（retitleTabs）', () => {
  beforeEach(() => setActivePinia(createPinia()));

  it('标题按现在的路由换；整个页签对象换掉，页签栏才会马上重画', () => {
    const store = useTabbarStore();
    store.tabs = [
      { fullPath: '/billing/bills', meta: { title: '账单管理' } },
      {
        fullPath: '/vm/overview',
        meta: { newTabTitle: '云服务器 · 总览', title: '总览' },
      },
    ] as never;
    const before = [...store.tabs];
    retitleTabs(router);
    expect(store.tabs[0]!.meta.title).toBe('Bills');
    expect(store.tabs[1]!.meta.title).toBe('Overview');
    expect(store.tabs[1]!.meta.newTabTitle).toBe('Servers · Overview');
    expect(store.tabs[0]).not.toBe(before[0]);
  });

  it('页面自己设的标题（实例名）不动；路由没有了的页签不动', () => {
    const store = useTabbarStore();
    store.tabs = [
      {
        fullPath: '/vm/instances/7',
        meta: { newTabTitle: 'demo-web-prod-03', title: '实例详情' },
      },
      { fullPath: '/gone', meta: { title: '下架的页面' } },
    ] as never;
    retitleTabs(router);
    expect(store.tabs[0]!.meta.newTabTitle).toBe('demo-web-prod-03');
    expect(store.tabs[0]!.meta.title).toBe('Instance');
    expect(store.tabs[1]!.meta.title).toBe('下架的页面');
  });

  it('标题都对的时候什么都不换', () => {
    const store = useTabbarStore();
    store.tabs = [
      { fullPath: '/billing/bills', meta: { title: 'Bills' } },
    ] as never;
    const before = store.tabs[0];
    retitleTabs(router);
    expect(store.tabs[0]).toBe(before);
  });
});

describe('换身份时清掉上一个身份的页签（claimTabs）', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    sessionStorage.clear();
  });
  const open = () => {
    const store = useTabbarStore();
    store.tabs = [
      { fullPath: '/dashboard', meta: { affixTab: true, title: '工作台' } },
      { fullPath: '/tenants/1', meta: { title: '租户详情' } },
    ] as never;
    return store;
  };

  it('管理员开的页签，换成客户身份时清掉（钉住的也清）；记下现在是谁的', () => {
    sessionStorage.setItem('smart_tabs_owner', 'admin');
    const store = open();
    expect(claimTabs('user')).toBe(true);
    expect(store.tabs).toHaveLength(0);
    expect(sessionStorage.getItem('smart_tabs_owner')).toBe('user');
  });

  it('反过来也清', () => {
    sessionStorage.setItem('smart_tabs_owner', 'user');
    const store = open();
    expect(claimTabs('admin')).toBe(true);
    expect(store.tabs).toHaveLength(0);
  });

  it('还是同一个身份（刷新页面）：页签留着', () => {
    sessionStorage.setItem('smart_tabs_owner', 'user');
    const store = open();
    expect(claimTabs('user')).toBe(false);
    expect(store.tabs).toHaveLength(2);
  });

  it('没记过是谁开的：有页签就清（分不出是谁的），没页签只记一笔', () => {
    const store = open();
    expect(claimTabs('user')).toBe(true);
    expect(store.tabs).toHaveLength(0);
    sessionStorage.clear();
    expect(claimTabs('admin')).toBe(false);
    expect(sessionStorage.getItem('smart_tabs_owner')).toBe('admin');
  });
});
