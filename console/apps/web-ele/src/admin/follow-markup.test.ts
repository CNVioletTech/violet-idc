import { describe, expect, it } from 'vitest';

import { splitMarkupWarnings } from './follow-markup';

/** 后端 upstream_follow.go 里原样的几句 */
const NEG =
  '周期「月付」按当前加价规则算出的售价为负，已按 0 处理，请检查加价规则';
const NEG2 =
  '周期「年付」按当前加价规则算出的售价为负，已按 0 处理，请检查加价规则';
const SKIP =
  '上游周期「按小时」是按小时计费，本地小时计费不支持档位定价，已跳过';

describe('改加价规则以后的提醒怎么分（R5）', () => {
  it('售价为负按 0 处理的单独挑出来，别的提醒照原来的先后留着', () => {
    expect(splitMarkupWarnings([SKIP, NEG, NEG2])).toEqual({
      others: [SKIP],
      zeroed: [NEG, NEG2],
    });
  });

  it('没有提醒、不是数组、空串：两组都是空的', () => {
    for (const w of [undefined, null, [], '', {}, ['', '  ']]) {
      expect(splitMarkupWarnings(w)).toEqual({ others: [], zeroed: [] });
    }
  });

  it('只有别的提醒：都在 others 里', () => {
    expect(splitMarkupWarnings([SKIP])).toEqual({
      others: [SKIP],
      zeroed: [],
    });
  });
});
