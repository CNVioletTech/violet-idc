import type { RuleSpec } from './spec-rules';

import { describe, expect, it } from 'vitest';

type Impl = Pick<typeof import('./spec-rules'), 'checkRules' | 'visibleMap'>;

/**
 * 规格显示条件要一层一层判断：条件引用的规格自己也藏着时，按没选算。
 * 和后端 pkg/specrule 的 Visible 同一套用例；前台、后台各有一份实现（utils/ 和 adm/utils/），都跑这一份。
 */
export const visibleCases = (impl: Impl) =>
  describe('规格显示条件', () => {
    const spec = (code: string, when?: Record<string, string>): RuleSpec => ({
      code,
      name: code,
      when,
    });
    // a 要 b=1，b 要 c=1；故意把子项排在父项前面
    const chain = [spec('a', { b: '1' }), spec('b', { c: '1' }), spec('c')];

    it.each([
      [
        '父项自己就藏着：子项跟着藏',
        { a: '9', b: '1', c: '0' },
        [false, false],
      ],
      ['一层一层都满足', { a: '9', b: '1', c: '1' }, [true, true]],
      ['只差最近的一层', { a: '9', b: '2', c: '1' }, [false, true]],
      ['最上面那项没选', { a: '9', b: '1' }, [false, false]],
      ['按取值比，不按字面', { b: ' 1 ', c: '1.0' }, [true, true]],
      ['科学记数也认', { b: '1', c: '1e0' }, [true, true]],
      ['空串算没选', { a: '9', b: '1', c: '' }, [false, false]],
    ])('%s', (_t, sel, [a, b]) => {
      expect(impl.visibleMap(chain, sel as Record<string, string>)).toEqual({
        a,
        b,
        c: true,
      });
    });

    it('互相依赖（配错了）：不死循环，按不显示', () => {
      const loop = [spec('x', { y: '1' }), spec('y', { x: '1' })];
      expect(impl.visibleMap(loop, { x: '2', y: '1' })).toEqual({
        x: false,
        y: false,
      });
    });

    it('条件引用的不是规格模板里的项：只看它的值', () => {
      const list = [spec('a', { line: '2' })];
      expect(impl.visibleMap(list, { line: '2' })).toEqual({ a: true });
      expect(impl.visibleMap(list, { line: '3' })).toEqual({ a: false });
    });

    it('藏起来的规格不参与组合规则', () => {
      const rules = [
        {
          // eslint-disable-next-line unicorn/no-thenable -- 规则的字段名就叫 then
          then: [{ code: 'd', op: 'in', values: ['1'] }],
          when: [{ code: 'a', op: 'in', values: ['9'] }],
        },
      ];
      const specs = [...chain, spec('d')];
      const sel = { a: '9', b: '1', c: '0', d: '2' };
      expect(impl.checkRules(specs, rules, sel)).toEqual([]);
      expect(impl.checkRules(specs, rules, { ...sel, c: '1' })).toHaveLength(1);
    });
  });
