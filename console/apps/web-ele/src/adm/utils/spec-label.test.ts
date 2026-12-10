import { describe, expect, it, vi } from 'vitest';

/**
 * 后台显示规格的四个函数（订单详情弹窗、实例详情的「产品配置」用它们）都不能把下划线开头的内部键露出来。
 * 后端 971cc1aa 起订单、实例、开通结果页返回的 specs 里又有 `_addons` 了（增值服务明细，是一个对象数组；
 * 40cf487 去掉过、这次恢复），`_route_id` / `_domain_id` 照旧不返回——这里的过滤不是兜底，是必须的。
 */
vi.mock('@/i18n', () => ({
  default: { global: { locale: { value: 'zh-CN' } } },
}));
vi.mock('@/utils/login-mode', () => ({ getLoginMode: () => 'admin' }));

const {
  isInternalSpecKey,
  specEntries,
  specEntriesWith,
  specsText,
  specsTextWith,
} = await import('./spec-label');

/** 后端 971cc1aa 返回的样子：带增值服务的订单 / 实例 */
const specs = {
  _addons: [
    { id: 3, name: '快照服务', price: '10.00' },
    { id: 5, name: '数据盘扩容', price: '20.00' },
  ],
  cpu: 2,
  line_id: '58',
  memory_gb: 4,
};
/** 老后端、原样搬表的数据还会带的另外两个内部键 */
const legacy = { ...specs, _domain_id: 47, _route_id: 12 };
const labels = {
  line_id: { name: '线路', options: { '58': '香港 CN2' }, unit: '' },
};

describe('后台的规格文字：下划线开头的内部键不显示', () => {
  it('_addons 不出现在规格里，也不会被拼成 [object Object]', () => {
    for (const s of [specs, legacy]) {
      const texts = [
        specsText(s),
        specsTextWith(s, labels),
        JSON.stringify(specEntries(s)),
        JSON.stringify(specEntriesWith(s, labels)),
      ];
      for (const t of texts) {
        expect(t).not.toContain('_addons');
        expect(t).not.toContain('[object Object]');
        expect(t).not.toContain('快照服务');
        expect(t).not.toContain('_route_id');
        expect(t).not.toContain('_domain_id');
      }
    }
  });

  it('其余规格照常显示', () => {
    expect(specsText(specs)).toBe('CPU 2 核 / line_id 58 / 内存 4 GB');
    expect(specsTextWith(specs, labels)).toBe(
      'CPU 2 核 / 线路 香港 CN2 / 内存 4 GB',
    );
    expect(specEntries(legacy).map((e) => e.key)).toEqual([
      'cpu',
      'line_id',
      'memory_gb',
    ]);
    expect(specEntriesWith(legacy, labels)).toEqual([
      { key: 'cpu', label: 'CPU', value: '2 核' },
      { key: 'line_id', label: '线路', value: '香港 CN2' },
      { key: 'memory_gb', label: '内存', value: '4 GB' },
    ]);
  });

  it('只有 _addons 的规格：显示成空（订单详情弹窗这时写「-」）', () => {
    expect(specsText({ _addons: specs._addons })).toBe('');
    expect(specsTextWith({ _addons: specs._addons }, null)).toBe('');
    expect(specEntries({ _addons: specs._addons })).toEqual([]);
  });

  it('内部键的判断：下划线开头', () => {
    expect(isInternalSpecKey('_addons')).toBe(true);
    expect(isInternalSpecKey('_route_id')).toBe(true);
    expect(isInternalSpecKey('line_id')).toBe(false);
    expect(isInternalSpecKey('data_center_id')).toBe(false);
  });
});
