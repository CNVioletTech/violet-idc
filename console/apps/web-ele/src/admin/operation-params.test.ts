import { describe, expect, it, vi } from 'vitest';

vi.mock('#/admin/kit/i18n', () => ({
  t: (s: string, p?: Record<string, any>) =>
    s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? '')),
}));
const { operationParamsText: text } = await import('./operation-params');

describe('操作日志的「请求内容」', () => {
  it('正文没记下来的：写「内容未记录（N 字节）」；网址上的参数接在后面', () => {
    expect(text('{"body":{"unparsed":true,"size":123}}')).toBe(
      '内容未记录（123 字节）',
    );
    expect(text('{"unparsed":true,"size":8}')).toBe('内容未记录（8 字节）');
    expect(text('{"body":{"unparsed":true,"size":5},"query":{"a":"1"}}')).toBe(
      '内容未记录（5 字节） {"a":"1"}',
    );
    expect(text('{"body":{"unparsed":true,"size":5},"query":{}}')).toBe(
      '内容未记录（5 字节）',
    );
  });

  it('站长清过的：写「已清理」', () => {
    expect(text('{"cleaned":true}')).toBe('已清理');
  });

  it('别的原样显示；没有的写「-」', () => {
    const raw = '{"body":{"remark":"改一下","secret":"***"}}';
    expect(text(raw)).toBe(raw);
    expect(text('不是 JSON 的老数据')).toBe('不是 JSON 的老数据');
    expect(text('123')).toBe('123');
    for (const v of ['', null, undefined]) expect(text(v)).toBe('-');
  });
});
