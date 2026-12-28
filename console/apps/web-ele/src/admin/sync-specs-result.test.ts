import { describe, expect, it } from 'vitest';

import {
  buildSyncSpecsView,
  planLabel,
  pricingPageTo,
  specLabel,
} from './sync-specs-result';

/** 接口约定里的样例回包 */
const SAMPLE = {
  below_cost: [
    {
      cost: '4100.00',
      cycle_name: '月付',
      plan_id: 12,
      plan_name: '月付',
      price: '500.00',
      quantity: '500',
      range: '101-500个',
      spec_code: 'ip',
      spec_name: 'IP 数量',
    },
  ],
  cost_priced: [
    {
      cycle_name: '月付',
      kind: 'new_option',
      plan_id: 12,
      plan_name: '月付',
      price: '60.00',
      range: '4核',
      spec_code: 'cpu',
      spec_name: 'CPU',
    },
    {
      cycle_name: '月付',
      kind: 'rewritten',
      old_price: '5M 20.00、10M 45.00',
      plan_id: 12,
      plan_name: '月付',
      price: '3.0000/M',
      spec_code: 'bw',
      spec_name: '带宽',
    },
    {
      cycle_name: '年付',
      kind: 'range',
      plan_id: 13,
      plan_name: '年付',
      price: '5.0000/个',
      range: '101-200个',
      spec_code: 'ip',
      spec_name: 'IP 数量',
    },
  ],
  duplicates: [
    {
      cycle_name: '月付',
      kept: '1-100个 9.0000/个',
      plan_id: 12,
      plan_name: '月付',
      removed: ['1-100个 5.0000/个'],
      resolved: true,
      spec_code: 'ip',
      spec_name: 'IP 数量',
    },
    {
      cycle_name: '年付',
      kept: '4核 60.00',
      plan_id: 13,
      plan_name: '年付',
      range: '4核',
      removed: ['4核 80.00'],
      resolved: false,
      spec_code: 'cpu',
      spec_name: 'CPU',
    },
  ],
  held: [
    {
      plans: [
        {
          cycle_name: '年付',
          plan_id: 13,
          plan_name: '年付',
          reason: '上游没给它在这个计费周期的价',
        },
      ],
      range: '101-200个',
      spec_code: 'ip',
      spec_name: 'IP 数量',
      value: '101',
      value_end: '201',
    },
    {
      plans: [
        {
          cycle_name: '月付',
          plan_id: 12,
          plan_name: '月付',
          reason: '上游档位价未能读取：上游超时',
        },
      ],
      retry: true,
      spec_code: 'bak',
      spec_name: '备份',
    },
  ],
  priced: 2,
  rules: 0,
  synced: 5,
  warnings: [
    '「CPU」4核 是上游新增的，已按上游成本价写进方案「月付」，请到计价页改成你的售价',
  ],
};

describe('同步上游规格的结果怎么画', () => {
  it('按成本价补的：按方案分组，组里「已重写」的排前面并标红', () => {
    const v = buildSyncSpecsView(SAMPLE);
    expect(v.costGroups.map((g) => [g.planId, g.planName])).toEqual([
      [12, '月付'],
      [13, '年付'],
    ]);
    const month = v.costGroups[0]!.rows;
    expect(month.map((r) => [r.spec_code, r.title, r.danger])).toEqual([
      ['bw', '已重写，请核对', true],
      ['cpu', '新增档位', false],
    ]);
    // 重写的那一项把原来的价带着，给站长核对
    expect(month[0]!.old_price).toBe('5M 20.00、10M 45.00');
    expect(v.costGroups[1]!.rows[0]!.title).toBe('数量范围');
    expect(v.rewritten).toBe(1);
  });

  it('低于成本的、写重了没法自动收的，单独拎出来放最上面', () => {
    const v = buildSyncSpecsView(SAMPLE);
    expect(v.belowCost).toHaveLength(1);
    expect(v.belowCost[0]!.cost).toBe('4100.00');
    expect(v.unresolved.map((d) => d.spec_code)).toEqual(['cpu']);
    expect(v.resolved.map((d) => d.spec_code)).toEqual(['ip']);
  });

  it('先没放开的：要配价的和「再同步一次就行」的分开', () => {
    const v = buildSyncSpecsView(SAMPLE);
    expect(v.heldToPrice.map((h) => h.spec_code)).toEqual(['ip']);
    expect(v.heldToPrice[0]!.value).toBe('101');
    expect(v.heldRetry.map((h) => h.spec_code)).toEqual(['bak']);
  });

  it('要动手的数出来；后端的原话一条不落', () => {
    const v = buildSyncSpecsView(SAMPLE);
    // 低于成本 1 + 写重没法收 1 + 按成本价补 3 + 先没放开 2
    expect(v.todo).toBe(7);
    expect(v.hasDetail).toBe(true);
    expect(v.warnings).toEqual(SAMPLE.warnings);
  });

  it('对照：老回包只有 warnings，照样有东西可列', () => {
    const v = buildSyncSpecsView({ synced: 3, warnings: ['档位价未生成：x'] });
    expect(v.todo).toBe(0);
    expect(v.costGroups).toEqual([]);
    expect(v.hasDetail).toBe(true);
    expect(v.warnings).toEqual(['档位价未生成：x']);
  });

  it('对照：什么都没有（或回包是空的）就不用弹结果页', () => {
    expect(buildSyncSpecsView({ priced: 0, synced: 3 }).hasDetail).toBe(false);
    expect(buildSyncSpecsView(null).hasDetail).toBe(false);
    expect(buildSyncSpecsView(undefined).todo).toBe(0);
  });

  it('不认识的 kind 照原样显示，不丢', () => {
    const v = buildSyncSpecsView({
      cost_priced: [
        {
          cycle_name: '月付',
          kind: 'something_new',
          plan_id: 1,
          plan_name: '月付',
          spec_code: 'x',
          spec_name: 'X',
        },
      ],
    });
    expect(v.costGroups[0]!.rows[0]!.title).toBe('something_new');
    expect(v.costGroups[0]!.rows[0]!.danger).toBe(false);
  });

  it('称呼：方案名和周期名不一样才两个都写；规格带档位', () => {
    expect(planLabel('月付', '月付')).toBe('月付');
    expect(planLabel('标准版', '年付')).toBe('标准版（年付）');
    expect(planLabel('', '年付')).toBe('年付');
    expect(specLabel('CPU', '4核')).toBe('CPU 4核');
    expect(specLabel('备份')).toBe('备份');
    expect(pricingPageTo(9)).toBe('/catalog/products/9/pricing');
  });
});
