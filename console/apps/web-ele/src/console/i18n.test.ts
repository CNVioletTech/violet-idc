import type { RouteRecordRaw } from 'vue-router';

import { afterEach, describe, expect, it } from 'vitest';

import {
  lineTabTitle,
  locale,
  localizeClientRoutes,
  railName,
  savedClientLang,
  setClientLocale,
  t,
} from './i18n';

const routes = [
  { meta: { icon: 'x', title: '总览' }, name: 'Overview', path: '/overview' },
  {
    children: [
      { meta: { title: '实例' }, name: 'vm:i', path: '/vm/instances' },
      { meta: { title: '运营起的名字' }, name: 'vm:x', path: '/vm/x' },
    ],
    meta: { title: '云服务器' },
    name: 'line:vm',
    path: '/vm',
  },
  { meta: { title: '购物车' }, name: 'Cart', path: '/cart' },
] as unknown as RouteRecordRaw[];

afterEach(async () => {
  localStorage.clear();
  await setClientLocale('zh_CN');
});

describe('客户端的中英文', () => {
  it('没选过语言是中文；和后台记在不同的地方', () => {
    expect(savedClientLang()).toBe('zh_CN');
    localStorage.setItem('smart_admin_lang', 'en');
    expect(savedClientLang()).toBe('zh_CN');
    localStorage.setItem('smart_client_lang', 'en');
    expect(savedClientLang()).toBe('en');
  });

  it('中文下词条按原文显示，路由原样返回', () => {
    expect(t('总览')).toBe('总览');
    expect(t('共 {n} 项服务', { n: 3 })).toBe('共 3 项服务');
    expect(localizeClientRoutes(routes)).toBe(routes);
  });

  it('英文下菜单、页签标题换成英文：窄侧栏用短名，词表里没有的原样', async () => {
    await setClientLocale('en');
    expect(locale.value).toBe('en');
    expect(t('共 {n} 项服务', { n: 3 })).toBe('3 services');
    const out = localizeClientRoutes(routes);
    expect(out[0]!.meta!.title).toBe('Overview');
    // 窄侧栏只有 72px：云服务器的全称是 Cloud servers，侧栏上用短名
    expect(out[1]!.meta!.title).toBe('Servers');
    expect(railName('云服务器')).toBe('Servers');
    expect(t('云服务器')).toBe('Cloud servers');
    expect(out[1]!.children![0]!.meta!.title).toBe('Instances');
    expect(out[1]!.children![1]!.meta!.title).toBe('运营起的名字');
    expect(out[2]!.meta!.title).toBe('Cart');
    // 不改传进来的
    expect(routes[1]!.meta!.title).toBe('云服务器');
  });

  it('产品线里的页面，页签上带着线名；英文下线名和页面名各自换', async () => {
    expect(lineTabTitle('云服务器', '总览')).toBe('云服务器 · 总览');
    const withTab = [
      {
        children: [
          {
            meta: { newTabTitle: '云服务器 · 总览', title: '总览' },
            name: 'vm:o',
            path: '/vm/overview',
          },
        ],
        meta: { title: '云服务器' },
        name: 'line:vm',
        path: '/vm',
      },
    ] as unknown as RouteRecordRaw[];
    await setClientLocale('en');
    const out = localizeClientRoutes(withTab);
    expect(out[0]!.children![0]!.meta!.newTabTitle).toBe('Servers · Overview');
    // 菜单里的名字不带线名
    expect(out[0]!.children![0]!.meta!.title).toBe('Overview');
  });
});
