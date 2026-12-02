import { describe, expect, it, vi } from 'vitest';

import { decodeEntities, htmlToLines } from './html-lines';

// storefront.ts 引的这两个模块要发请求，这里只测 parseDesc
vi.mock('#/api/request', () => ({ requestClient: {} }));
vi.mock('#/console/site', () => ({ loadSite: async () => {}, siteBlocks: {} }));

const { parseDesc, parseTagline } = await import('#/api/storefront');

describe('htmlToLines', () => {
  it('纯文本原样按行拆', () => {
    expect(htmlToLines('香港 CN2 线路\r\nCPU：2 核\n\n内存：4G ')).toEqual([
      '香港 CN2 线路',
      'CPU：2 核',
      '内存：4G',
    ]);
    expect(htmlToLines('')).toEqual([]);
    expect(htmlToLines(null)).toEqual([]);
  });

  it('老财务：每行一个 li', () => {
    const s =
      '<li><strong>核心：</strong>2H</li>\n<li><strong>内存：</strong>4G</li>\n<li><strong>带宽：</strong>500M</li>';
    expect(htmlToLines(s)).toEqual(['核心：2H', '内存：4G', '带宽：500M']);
  });

  it('老财务：一个 ul 包住一整段', () => {
    const s =
      '<ul><li><strong>核心：</strong>2H</li><li><strong>内存：</strong>4G</li><li><strong>带宽：</strong>500M</li></ul>';
    expect(htmlToLines(s)).toEqual(['核心：2H', '内存：4G', '带宽：500M']);
  });

  it('魔方迁移：h6 + br', () => {
    const s = '<h6>湖北十堰电信</h6>CPU：E5-2680<br>内存：16G<br/>带宽：30M';
    expect(htmlToLines(s)).toEqual([
      '湖北十堰电信',
      'CPU：E5-2680',
      '内存：16G',
      '带宽：30M',
    ]);
  });

  it('实体解码', () => {
    expect(
      htmlToLines(
        '<p>A&nbsp;&amp;&nbsp;B</p><p>&lt;b&gt;粗&lt;/b&gt;&#20013;&#x6587;</p>',
      ),
    ).toEqual(['A & B', '<b>粗</b>中文']);
    expect(decodeEntities('&unknown; &#0; &#xD800; &yen;9')).toBe(
      '&unknown;     ¥9',
    );
  });

  it('脚本、事件属性一律只剩文字', () => {
    const s =
      '<script>alert(1)</script><img src=x onerror="alert(2)">安全<style>p{color:red}</style><svg><g onload="x()">恶意</g></svg><iframe src="javascript:alert(3)">嵌入</iframe>的<a href="javascript:alert(4)">链接</a>';
    const out = htmlToLines(s);
    expect(out).toEqual(['安全的链接']);
    expect(out.join('')).not.toMatch(/[<>]|alert|onerror|javascript/);
  });

  it('属性值里有 > 也不会漏出标签', () => {
    expect(htmlToLines('<span title="a>b" data-x=\'c>d\'>文字</span>')).toEqual(
      ['文字'],
    );
  });

  it('没闭合的 script 把后面的全吃掉，不漏出来', () => {
    expect(htmlToLines('前面<script>alert(1)')).toEqual(['前面']);
  });

  it('注释、声明去掉', () => {
    expect(htmlToLines('<!doctype html><!-- 备注 -->正文<?xml x?>')).toEqual([
      '正文',
    ]);
  });

  it('表格按单元格断行', () => {
    expect(
      htmlToLines(
        '<table><tr><td>CPU：2 核</td><td>内存：4G</td></tr></table>',
      ),
    ).toEqual(['CPU：2 核', '内存：4G']);
  });
});

describe('parseDesc', () => {
  it('普通「一句话 + 名称：值」写法和以前一样', () => {
    expect(
      parseDesc('香港 CN2 直连，适合建站\nCPU：2 核\n内存：4 GB\n地区：香港'),
    ).toEqual({
      intro: '香港 CN2 直连，适合建站',
      region: '香港',
      specs: [
        { name: 'CPU', value: '2 核' },
        { name: '内存', value: '4 GB' },
      ],
    });
  });

  it('老财务 li 写法：没有介绍句，全部当规格', () => {
    expect(
      parseDesc(
        '<li><strong>核心：</strong>2H</li><li><strong>内存：</strong>4G</li><li><strong>带宽：</strong>500M</li>',
      ),
    ).toEqual({
      intro: '',
      region: '',
      specs: [
        { name: '核心', value: '2H' },
        { name: '内存', value: '4G' },
        { name: '带宽', value: '500M' },
      ],
    });
  });

  it('魔方迁移的 h6 / br 写法', () => {
    const d = parseDesc(
      '<h6>湖北十堰电信</h6>CPU：E5-2680<br>内存：16G<br>带宽：30M',
    );
    expect(d.intro).toBe('湖北十堰电信');
    expect(d.specs).toHaveLength(3);
  });

  it('带脚本的简介：介绍和规格里都没有标签', () => {
    const d = parseDesc(
      '<p>好<img src=x onerror=alert(1)>机器</p><li>CPU：<b>2</b> 核</li>',
    );
    expect(d.intro).toBe('好机器');
    expect(d.specs).toEqual([{ name: 'CPU', value: '2 核' }]);
  });

  it('标语里的 HTML 也转成行', () => {
    expect(
      parseTagline('<p>稳定快速</p><ul><li>BGP</li><li>防御</li></ul>'),
    ).toEqual({
      points: ['BGP', '防御'],
      tagline: '稳定快速',
    });
  });
});
