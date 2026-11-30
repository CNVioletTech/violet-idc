import { beforeEach, describe, expect, it } from 'vitest';

import {
  collapseSlashes,
  getAdminEntry,
  loginPathOf,
  markSiteAuthed,
  readBack,
  readRedirect,
  setAdminEntry,
} from './mode';

describe('readBack（登录页上的 ?back=）', () => {
  it.each([
    '/act/',
    '/act/?tab=2',
    '/',
    '/help/a.html#q1',
    '/search.html?q=云服务器',
    // 冒号在第一个 / 之后的是路径的一部分，不是协议
    '/a:b',
    '/news/?t=10:30',
  ])('站内路径原样返回：%j', (v) => {
    expect(readBack(v)).toBe(v);
  });

  it.each([
    // 协议相对地址、反斜杠：浏览器会当成去别的站
    '//evil.com',
    '//evil.com/act/',
    String.raw`/\evil.com`,
    String.raw`/act\..\x`,
    // 带协议
    'https://x',
    'http://example.com/act/',
    'javascript:alert(1)',
    'data:text/html,hi',
    // 不是以 / 开头的
    'act/',
    ' /act/',
    '',
    // 控制字符：浏览器会删掉 Tab、换行，/\t/evil.com 就成了 //evil.com
    '/\t/evil.com',
    '/\n/evil.com',
    '/act/\r',
    '/act/\u0000',
    '/act/\u007F',
    '/act/\u0085',
  ])('不合格的当没有：%j', (v) => {
    expect(readBack(v)).toBe('');
  });

  it('不是字符串的当没有', () => {
    expect(readBack(undefined)).toBe('');
    expect(readBack(null)).toBe('');
    expect(readBack(1)).toBe('');
  });

  it('不再解码：路由器已经解码过一次，%2F 之类原样保留', () => {
    expect(readBack('/act/%2F%2Fevil.com')).toBe('/act/%2F%2Fevil.com');
    expect(readBack('%2Fact%2F')).toBe('');
  });

  it('同名参数出现多次时看第一个', () => {
    expect(readBack(['/act/', '//evil.com'])).toBe('/act/');
    expect(readBack(['//evil.com', '/act/'])).toBe('');
  });
});

describe('markSiteAuthed（官网页头的 sf-authed 记录）', () => {
  beforeEach(() => localStorage.clear());

  it('客户登录着：记 "1"', () => {
    markSiteAuthed(true);
    expect(localStorage.getItem('sf-authed')).toBe('1');
  });

  it('客户退出：删掉', () => {
    localStorage.setItem('sf-authed', '1');
    markSiteAuthed(false);
    expect(localStorage.getItem('sf-authed')).toBeNull();
  });
});

describe('readRedirect（登录页上的 ?redirect=）', () => {
  it.each([
    ['/billing/bills', '/billing/bills'],
    ['/billing/bills?status=1', '/billing/bills?status=1'],
    // 早先编码过一次的写法照样认
    ['%2Fbilling%2Fbills', '/billing/bills'],
    // 套娃：登录页自己被套进去时取最里面那一层
    ['/auth/login?redirect=/cart', '/cart'],
    ['/e/abcd1234?redirect=/dashboard', '/dashboard'],
  ])('站内路径：%j → %j', (v, want) => {
    expect(readRedirect(v)).toBe(want);
  });

  it.each([
    // 2.5.0.0 生产上守卫写出来过的
    '//console/e/abcd1234',
    '//evil.example.com',
    '//evil.example.com/x',
    '%2F%2Fevil.example.com',
    String.raw`/\evil.example.com`,
    'https://evil.example.com',
    'http://evil.example.com/x',
    'https%3A%2F%2Fevil.example.com',
    'javascript:alert(1)',
    '/\t/evil.example.com',
    '',
    // 套娃里面那一层不合格
    '/auth/login?redirect=//evil.example.com',
  ])('开放跳转和不合格的一律丢掉：%j', (v) => {
    expect(readRedirect(v)).toBe('');
  });
});

describe('collapseSlashes（地址里连续的斜杠）', () => {
  it.each([
    ['//console/e/abcd1234', '/console/e/abcd1234'],
    ['/console//e/abcd1234', '/console/e/abcd1234'],
    ['///console///billing//bills', '/console/billing/bills'],
    ['/console/e/abcd1234', '/console/e/abcd1234'],
    ['/', '/'],
  ])('%j → %j', (v, want) => {
    expect(collapseSlashes(v)).toBe(want);
  });
});

describe('管理员入口码：登录过期后回哪', () => {
  beforeEach(() => {
    localStorage.clear();
    sessionStorage.clear();
  });

  it('记着入口码的管理员：回 /e/<入口码>', () => {
    setAdminEntry('abcd1234');
    expect(getAdminEntry()).toBe('abcd1234');
    expect(loginPathOf('admin')).toBe('/e/abcd1234');
  });

  it('客户一律回客户登录页', () => {
    setAdminEntry('abcd1234');
    expect(loginPathOf('user')).toBe('/auth/login');
  });

  it('经典版只在本标签页 sessionStorage 里记过的也认', () => {
    sessionStorage.setItem('smart_admin_entry', 'zdhxhs');
    expect(getAdminEntry()).toBe('zdhxhs');
    expect(loginPathOf('admin')).toBe('/e/zdhxhs');
  });

  it('格式不对的入口码不记也不认', () => {
    setAdminEntry('../x');
    setAdminEntry('');
    expect(localStorage.getItem('smart_admin_entry')).toBeNull();
    localStorage.setItem('smart_admin_entry', 'Bad-Code');
    expect(getAdminEntry()).toBe('');
    expect(loginPathOf('admin')).toBe('/auth/login');
  });
});
