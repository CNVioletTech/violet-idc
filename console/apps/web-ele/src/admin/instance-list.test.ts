import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import { describe, expect, it, vi } from 'vitest';

import { enBiz } from '#/adm/i18n/lang/en-biz';
import { enConsole } from '#/adm/i18n/lang/en-console';

// 词表不用真的：原样返回并替换 {v1}
vi.mock('#/admin/kit/i18n', () => ({
  t: (s: string, p?: Record<string, unknown>) =>
    s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? '')),
}));

const {
  digitsOnly,
  positiveId,
  productFilterLabel,
  upstreamExpiry,
  upstreamFirstTip,
  upstreamLead,
  upstreamSourceText,
} = await import('./instance-list');

/**
 * 实例列表 / 详情的上游到期、用户 ID、按商品筛用的小工具（admin/instance-list.ts）。
 * 样例照后端的接口约定和它存的响应样例（reports/v2.6.0.0/v26-instances/api-samples/instances-all.json）：
 * 上游早 10 天的、上游晚半小时的、上游不限期的、没有上游的、已终止的（上游更早但不标红）。
 */
const EARLY_10D = {
  expire_at: '2027-01-17 18:39:22',
  status: 1,
  upstream_expire_at: '2027-01-07 18:39:22',
  upstream_expire_read_at: '2026-12-08 16:39:22',
  upstream_expire_source: 'renew_sync',
  upstream_first: true,
  upstream_no_expiry: false,
};
const LATER_30MIN = {
  expire_at: '2026-12-28 18:39:22',
  status: 1,
  upstream_expire_at: '2026-12-28 19:09:22',
  upstream_expire_read_at: '2026-12-08 18:29:22',
  upstream_expire_source: 'pull',
  upstream_first: false,
  upstream_no_expiry: false,
};
const NO_EXPIRY = {
  expire_at: '2027-01-02 18:39:22',
  status: 1,
  upstream_expire_at: '',
  upstream_expire_read_at: '2026-12-07 18:39:22',
  upstream_expire_source: 'status',
  upstream_first: false,
  upstream_no_expiry: true,
};
const NO_UPSTREAM = {
  expire_at: '2026-12-23 18:39:22',
  status: 1,
  upstream_expire_at: '',
  upstream_expire_read_at: '',
  upstream_expire_source: '',
  upstream_first: false,
  upstream_no_expiry: false,
};
const TERMINATED = {
  expire_at: '2026-12-07 18:39:22',
  status: 4,
  upstream_expire_at: '2026-12-03 18:39:22',
  upstream_expire_read_at: '2026-12-05 18:39:22',
  upstream_expire_source: 'pull',
  upstream_first: false,
  upstream_no_expiry: false,
};
const fmt = (v?: string) => v || '-';

describe('上游到期：这台实例有没有、要不要标红', () => {
  it('读到过上游到期的：带到期时间、读取时间、来源；上游先到期的标红', () => {
    expect(upstreamExpiry(EARLY_10D)).toEqual({
      at: '2027-01-07 18:39:22',
      first: true,
      noExpiry: false,
      readAt: '2026-12-08 16:39:22',
      source: 'renew_sync',
    });
  });

  it('上游比本地晚的不标红', () => {
    expect(upstreamExpiry(LATER_30MIN)?.first).toBe(false);
    expect(upstreamExpiry(LATER_30MIN)?.at).toBe('2026-12-28 19:09:22');
  });

  it('上游不限期：没有到期时间，不标红，读取时间照样有', () => {
    expect(upstreamExpiry(NO_EXPIRY)).toEqual({
      at: '',
      first: false,
      noExpiry: true,
      readAt: '2026-12-07 18:39:22',
      source: 'status',
    });
  });

  it('没有上游、还没读到过的：null（列表那一格空着，详情不出这一块）', () => {
    expect(upstreamExpiry(NO_UPSTREAM)).toBeNull();
    expect(upstreamExpiry({})).toBeNull();
    expect(upstreamExpiry(null)).toBeNull();
    expect(upstreamExpiry()).toBeNull();
  });

  it('老后端不带这几个字段：当成没有上游，不报错', () => {
    expect(
      upstreamExpiry({ expire_at: '2027-01-01 00:00:00' } as any),
    ).toBeNull();
  });

  it('标不标红只认后端给的 upstream_first，不自己拿两个时间比（已终止的上游更早也不标红）', () => {
    expect(upstreamExpiry(TERMINATED)?.first).toBe(false);
    // 反过来：后端说上游先到期，就标红
    expect(
      upstreamExpiry({ ...LATER_30MIN, upstream_first: true })?.first,
    ).toBe(true);
    // 没有到期时间时不认这个标记（不会出现「上游不限期」还标红）
    expect(upstreamExpiry({ ...NO_EXPIRY, upstream_first: true })?.first).toBe(
      false,
    );
  });
});

describe('上游比本地早多少', () => {
  it('整天、带小时、不到一天、不到一小时', () => {
    expect(upstreamLead(EARLY_10D)).toBe('10 天');
    expect(
      upstreamLead({
        expire_at: '2027-01-17 18:39:22',
        upstream_expire_at: '2027-01-15 16:00:00',
      }),
    ).toBe('2 天 2 小时');
    expect(
      upstreamLead({
        expire_at: '2027-01-17 18:39:22',
        upstream_expire_at: '2027-01-17 13:00:00',
      }),
    ).toBe('5 小时');
    expect(
      upstreamLead({
        expire_at: '2027-01-17 18:39:22',
        upstream_expire_at: '2027-01-17 18:09:22',
      }),
    ).toBe('30 分钟');
  });

  it('上游并不早、缺时间、格式认不出：空串', () => {
    expect(upstreamLead(LATER_30MIN)).toBe('');
    expect(upstreamLead(NO_EXPIRY)).toBe('');
    expect(upstreamLead(NO_UPSTREAM)).toBe('');
    expect(
      upstreamLead({ expire_at: '明天', upstream_expire_at: '后天' }),
    ).toBe('');
    expect(upstreamLead(null)).toBe('');
  });

  it('两个时间是服务器同一个时区的写法，差值不跟浏览器时区走：跨夏令时切换那天也是整 10 天', () => {
    // 美国 2027-03-14 进夏令时：直接 new Date 按浏览器本地时区算的话会少一小时（9 天 23 小时）
    expect(
      upstreamLead({
        expire_at: '2027-03-20 12:00:00',
        upstream_expire_at: '2027-03-10 12:00:00',
      }),
    ).toBe('10 天');
  });
});

describe('上游先到期的提示', () => {
  it('写出上游哪天到期、比本地早多少、后果和怎么办', () => {
    const tip = upstreamFirstTip(EARLY_10D, fmt);
    expect(tip).toBe(
      '上游 2027-01-07 18:39:22 就到期，比本地早 10 天。客户以为还没到期，上游可能先停机。请到上游续费，或者核对本地的到期时间。',
    );
  });

  it('早多少算不出来时不写那半句', () => {
    const tip = upstreamFirstTip({ ...EARLY_10D, expire_at: '' }, fmt);
    expect(tip).toContain('上游 2027-01-07 18:39:22 就到期，比本地早。');
    expect(tip).toContain('上游可能先停机');
  });

  it('不是上游先到期的没有提示', () => {
    for (const row of [LATER_30MIN, NO_EXPIRY, NO_UPSTREAM, TERMINATED, null])
      expect(upstreamFirstTip(row, fmt)).toBe('');
  });
});

describe('从哪读到的', () => {
  it('四种来源各有说法，认不出的、没有的不写', () => {
    expect(upstreamSourceText('renew_sync')).toBe('续费同步前读取');
    expect(upstreamSourceText('pull')).toBe('拉取信息 / 定时同步');
    expect(upstreamSourceText('provision')).toBe('开通时带回');
    expect(upstreamSourceText('status')).toBe('查远端状态时带回');
    expect(upstreamSourceText('')).toBe('');
    expect(upstreamSourceText('someday')).toBe('');
    expect(upstreamSourceText()).toBe('');
  });
});

describe('地址参数、输入框里的 ID', () => {
  it('只认正整数', () => {
    expect(positiveId('13')).toBe(13);
    expect(positiveId(' 13 ')).toBe(13);
    expect(positiveId(13)).toBe(13);
    expect(positiveId(['13', '14'])).toBe(13);
    for (const bad of [
      '',
      '0',
      '-1',
      '1.5',
      'abc',
      '13abc',
      '1e3',
      0,
      -3,
      1.5,
      Number.NaN,
      null,
      undefined,
      {},
      '99999999999999999999',
    ])
      expect([bad, positiveId(bad)]).toEqual([bad, undefined]);
  });

  it('「用户 ID」输入框只留数字', () => {
    expect(digitsOnly('12a3')).toBe('123');
    expect(digitsOnly(' 7 ')).toBe('7');
    expect(digitsOnly('-5')).toBe('5');
    expect(digitsOnly('abc')).toBe('');
    expect(digitsOnly(undefined)).toBe('');
    expect(digitsOnly(42)).toBe('42');
  });

  it('商品筛选标签：有名字写名字，没有（商品不存在）写「商品 #id」', () => {
    expect(productFilterLabel(13, '香港云服务器（示例上游）')).toBe(
      '商品：香港云服务器（示例上游）',
    );
    expect(productFilterLabel(13, '')).toBe('商品 #13');
    expect(productFilterLabel(13)).toBe('商品 #13');
  });
});

/**
 * 这次加的界面文字都有英文词条（公共词表 en-biz.ts + en-console.ts，两个版本都带）：
 *  - 小工具和租户那一格是这次新写的文件，里面过词表的每一句都查得到；
 *  - 实例列表、实例详情、订单列表是老页面，只看这次加进去的那些句子（下面 ADDED）：词表里有、占位符和中文里的一样，
 *    而且确实还在用（页面改了说法，这里和词表要跟着改）。
 */
describe('这次加的界面文字都有英文词条', () => {
  const src = path.join(path.dirname(fileURLToPath(import.meta.url)), '..');
  const dict: Record<string, string> = { ...enBiz, ...enConsole };
  /** 和 scripts-local/i18n-coverage.mjs 认的写法一样 */
  const CALL = /(?:\$t|\bt)\(\s*(['"`])((?:\\.|(?!\1).)*)\1/gs;
  const keysOf = (file: string) => {
    const code = fs.readFileSync(path.join(src, file), 'utf8');
    return [...code.matchAll(CALL)]
      .filter((m) => !(m[1] === '`' && m[2]!.includes('${')))
      .map((m) => m[2]!.replaceAll(/\\(['"`\\])/g, '$1'))
      .filter((k) => /[一-鿿]/.test(k));
  };
  const holders = (s: string) =>
    [...new Set([...s.matchAll(/\{(\w+)\}/g)].map((m) => m[1]))].toSorted();
  const NEW_FILES = [
    'admin/instance-list.ts',
    'adm/components/smart/TenantCell.vue',
  ];
  const PAGES = [
    'adm/views/admin-tenant/instances/index.vue',
    'adm/views/admin-tenant/instance-detail/index.vue',
    'adm/views/finance/orders/index.vue',
  ];
  const ADDED = [
    '上游到期',
    '上游先到期',
    '上游不限期',
    '读取于',
    '没记读取时间',
    '只看上游先到期',
    '（上游到期读取于 {v1}）',
    '上游 {v1} 就到期，比本地早 {v2}。',
    '上游 {v1} 就到期，比本地早。',
    '客户以为还没到期，上游可能先停机。请到上游续费，或者核对本地的到期时间。',
    '{v1} 天 {v2} 小时',
    '{v1} 小时',
    '{v1} 分钟',
    '开通时带回',
    '拉取信息 / 定时同步',
    '续费同步前读取',
    '查远端状态时带回',
    '商品：{v1}',
    '商品 #{v1}',
    '只显示这个商品的实例，点 × 取消',
  ];

  it('新写的两个文件里过词表的每一句都有译文', () => {
    const missing: string[] = [];
    for (const f of NEW_FILES) {
      const keys = keysOf(f);
      expect([f, keys.length > 0]).toEqual([f, true]);
      for (const k of keys) if (!dict[k]?.trim()) missing.push(`${k} ← ${f}`);
    }
    expect(missing).toEqual([]);
  });

  it('这次新加的 20 句：词表里有，占位符和中文里的一样', () => {
    expect(ADDED).toHaveLength(20);
    for (const k of ADDED) {
      expect([k, !!enConsole[k]?.trim()]).toEqual([k, true]);
      expect([k, holders(enConsole[k]!)]).toEqual([k, holders(k)]);
    }
  });

  it('这 20 句都还在用；三个老页面用到的「用户 ID」「租户」老词条也在', () => {
    const used = new Set([...NEW_FILES, ...PAGES].flatMap((f) => keysOf(f)));
    expect(ADDED.filter((k) => !used.has(k))).toEqual([]);
    expect(dict['用户 ID']).toBe('User ID');
    expect(dict['租户']).toBe('Tenant');
    expect(dict['{v1} 天']).toBe('{v1} days');
  });
});
