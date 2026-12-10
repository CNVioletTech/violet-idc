import { describe, expect, it } from 'vitest';

import { normalizeTagline } from './tagline';

/**
 * 分类说明要能存多行：以前是单行输入框，带换行的内容在后台保存一次就被拼成一行，
 * 「第二行起显示为要点」在后台用不了。
 */
describe('normalizeTagline（官网商品的分类说明）', () => {
  it('多行原样留着：第一行说明，后面每行一条要点', () => {
    expect(
      normalizeTagline('弹性可扩展的云计算服务\n分钟级开通\n支持快照与备份'),
    ).toBe('弹性可扩展的云计算服务\n分钟级开通\n支持快照与备份');
  });

  it('Windows 换行、行首尾空白、空行都规整掉', () => {
    expect(normalizeTagline('  说明  \r\n\r\n 要点一 \r要点二\n\n')).toBe(
      '说明\n要点一\n要点二',
    );
  });

  it('多于 3 条要点不在这里删（官网只取前 3 条，以后端为准）', () => {
    expect(normalizeTagline('说明\n1\n2\n3\n4').split('\n')).toHaveLength(5);
  });

  it('只有一行的老数据不变', () => {
    expect(normalizeTagline('按月付费，几分钟开通')).toBe(
      '按月付费，几分钟开通',
    );
  });

  it('全是空白、不是字符串：当没填', () => {
    expect(normalizeTagline(' \n \n')).toBe('');
    expect(normalizeTagline(undefined)).toBe('');
    expect(normalizeTagline(null)).toBe('');
  });
});
