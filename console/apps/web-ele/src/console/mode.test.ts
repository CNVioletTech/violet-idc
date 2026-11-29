import { beforeEach, describe, expect, it } from 'vitest';

import { markSiteAuthed, readBack } from './mode';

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
