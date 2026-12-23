import type { SpecTemplate } from '#/api/shop';

import { describe, expect, it } from 'vitest';

import {
  canUnset,
  settleSpecs,
  specNote,
  specPayload,
  specValueText,
  startSpecs,
} from './change-specs';

const opt = (...vs: string[]) =>
  vs.map((v, i) => ({ id: i + 1, label: `${v} 档`, value: v }));
const tpl = (code: string, extra: Record<string, unknown> = {}) =>
  ({ code, id: 0, name: code, ...extra }) as unknown as SpecTemplate;

const CPU = tpl('cpu', { options: opt('2', '4') });
const MEM = tpl('mem', { default_value: '2', min_value: '1', unit: 'GB' });
const LINE = tpl('line', { options: opt('1', '2') });
const BW2 = tpl('bw2', {
  default_value: '20',
  options: opt('10', '20'),
  when: { line: '2' },
});
/** 又看 bw2 的一项 */
const BURST = tpl('burst', { options: opt('a'), when: { bw2: '20' } });

describe('升降配弹窗 · 规格取值', () => {
  it('机器上的取值不在选项里、读不出数：原样留着、原样交回去，不悄悄换成第一档', () => {
    const list = [CPU, MEM];
    const start = startSpecs(list, { cpu: '至强', mem: '32G' });
    const values = { ...start.values };
    const shown = settleSpecs(list, values, start);
    expect(specPayload(shown, values)).toEqual({ cpu: '至强', mem: '32G' });
    expect(specNote(CPU, values, start)).toBe('offered-no-more');
    // 只是写法老，32 还在卖：不说「已经不在可选范围里」
    expect(specNote(MEM, values, start)).toBe('old-format');
    expect(specValueText(CPU, '至强')).toBe('至强');
    expect(specValueText(MEM, '32G')).toBe('32G');
  });

  it('写法不同、数值相同的认得出是哪一档', () => {
    const start = startSpecs([CPU, MEM], { cpu: 4, mem: '8.0' });
    expect(start.values).toEqual({ cpu: '4', mem: 8 });
    expect(specNote(CPU, start.values, start)).toBeNull();
    expect(specValueText(MEM, 8)).toBe('8 GB');
  });

  it('数字在现在的上下限外面：写明，原样交回去；没配下限的 0 不算', () => {
    const cpu = tpl('cpu', { max_value: '64', min_value: '1' });
    const data = tpl('data', {});
    const start = startSpecs([cpu, data], { cpu: 128, data: 0 });
    expect(specNote(cpu, start.values, start)).toBe('offered-no-more');
    expect(specNote(data, start.values, start)).toBeNull();
    expect(specPayload([cpu], start.values)).toEqual({ cpu: 128 });
  });

  it('机器上没有的一项：空着、不交；选了才交', () => {
    const list = [CPU, MEM];
    const start = startSpecs(list, { cpu: '2' });
    const values = { ...start.values };
    let shown = settleSpecs(list, values, start);
    expect(shown.map((s) => s.code)).toEqual(['cpu', 'mem']);
    expect(specPayload(shown, values)).toEqual({ cpu: '2' });
    expect(specNote(MEM, values, start)).toBe('absent');
    values.mem = 4;
    shown = settleSpecs(list, values, start);
    expect(specPayload(shown, values)).toEqual({ cpu: '2', mem: 4 });
  });

  it('换了选项才出现的：填默认值、一层层带出来、标成新出现的；换回去又收走', () => {
    const list = [BURST, BW2, LINE];
    const start = startSpecs(list, { line: '1' });
    const values = { ...start.values };
    expect(settleSpecs(list, values, start)).toEqual([LINE]);
    values.line = '2';
    let shown = settleSpecs(list, values, start);
    expect(shown.map((s) => s.code)).toEqual(['burst', 'bw2', 'line']);
    expect(specPayload(shown, values)).toEqual({
      burst: 'a',
      bw2: '20',
      line: '2',
    });
    expect(specNote(BW2, values, start)).toBe('revealed');
    values.bw2 = '10';
    shown = settleSpecs(list, values, start);
    expect(shown.map((s) => s.code)).toEqual(['bw2', 'line']);
    values.line = '1';
    shown = settleSpecs(list, values, start);
    expect(specPayload(shown, values)).toEqual({ line: '1' });
    expect(values.bw2).toBe('');
  });

  it('条件引用的那一项机器上没有记录：机器上有的照样显示（它确实在用）', () => {
    const list = [BW2, LINE];
    const start = startSpecs(list, { bw2: '10' });
    const shown = settleSpecs(list, { ...start.values }, start);
    expect(shown.map((s) => s.code)).toEqual(['bw2', 'line']);
  });

  it('带单位的老写法：数在范围里、在选项里的只是写法老；不在的才是不卖了', () => {
    const cpu = tpl('cpu', { max_value: '64', min_value: '1' });
    const note = (sp: SpecTemplate, raw: unknown) => {
      const start = startSpecs([sp], { [sp.code]: raw });
      return specNote(sp, start.values, start);
    };
    expect(note(cpu, '2核')).toBe('old-format');
    expect(note(cpu, '128 核')).toBe('offered-no-more');
    expect(note(cpu, '至强')).toBe('offered-no-more');
    expect(note(CPU, '4核')).toBe('old-format');
    expect(note(CPU, '8核')).toBe('offered-no-more');
  });

  it('条件引用的规格被站长停用了：照机器上的取值判断，不把改了不起作用的选项露出来', () => {
    const list = [BURST, BW2];
    const start = startSpecs(list, { burst: 'a', bw2: '20', line: '1' });
    expect(settleSpecs(list, { ...start.values }, start)).toEqual([]);
    const on = startSpecs(list, { burst: 'a', bw2: '20', line: 2 });
    const shown = settleSpecs(list, { ...on.values }, on);
    expect(shown.map((s) => s.code)).toEqual(['burst', 'bw2']);
    // 停用的那一项只拿来判断，不提交
    expect(specPayload(shown, on.values)).toEqual({ burst: 'a', bw2: '20' });
  });

  it('选了还能退回「不加」的：只有机器上没有、打开时就显示着的', () => {
    const start = startSpecs([CPU, MEM, LINE, BW2], { cpu: '2' });
    expect(canUnset(CPU, start)).toBe(false);
    expect(canUnset(MEM, start)).toBe(true);
    expect(canUnset(BW2, start)).toBe(false);
  });

  it('互相依赖（配错了）不会没完没了', () => {
    const list = [
      tpl('x', { options: opt('1'), when: { y: '1' } }),
      tpl('y', { options: opt('1'), when: { x: '1' } }),
    ];
    const start = startSpecs(list, {});
    expect(settleSpecs(list, { ...start.values }, start)).toEqual([]);
  });
});
