import type { UpdateBadge, UpdateCheck } from '#/adm/api/smart/update';

import { describe, expect, it, vi } from 'vitest';

import {
  LATER_KEY,
  laterToday,
  localDay,
  pickNotice,
  rememberLater,
  setUpdateIntent,
  takeUpdateIntent,
  updateIntent,
  worthNotice,
} from './notice';

/**
 * 「新版本发布」弹窗什么时候弹（notice.ts）：
 * 有升级权限 → 角标说有新版本 → 这个版本今天没点过「稍后处理」→ 检查结果确实能升 → 弹。
 */
const memStore = (init: Record<string, string> = {}) => {
  const m = new Map(Object.entries(init));
  return {
    getItem: (k: string) => m.get(k) ?? null,
    map: m,
    setItem: (k: string, v: string) => void m.set(k, v),
  };
};
const NOW = new Date(2026, 11, 5, 9, 30);
const badge = (over: Partial<UpdateBadge> = {}): UpdateBadge => ({
  checked_at: '2026-12-05 09:00:00',
  latest_version: '2.5.0.4',
  plugin_updates: 0,
  product_update: true,
  version: '2.5.0.3',
  ...over,
});
const check = (
  info: Partial<NonNullable<UpdateCheck['info']>> = {},
  over: Partial<UpdateCheck> = {},
): UpdateCheck => ({
  enabled: true,
  info: {
    blocked: false,
    channel: 'stable',
    has_update: true,
    min_version: '',
    notes: '【问题修复】\n1. 修好了。',
    published_at: '2026-12-04 10:03:42',
    sha256: 'a'.repeat(64),
    url: 'https://auth.example.com/dl/x.tar.gz',
    version: '2.5.0.4',
    ...info,
  },
  running: false,
  version: '2.5.0.3',
  ...over,
});
const deps = (over: Record<string, unknown> = {}) => ({
  badge: vi.fn(async () => badge()),
  can: vi.fn(() => true),
  check: vi.fn(async () => check()),
  now: NOW,
  path: '/dashboard',
  store: memStore(),
  ...over,
});

describe('稍后处理按版本、按天记在本地', () => {
  it('日期按浏览器本地的年月日', () => {
    expect(localDay(new Date(2026, 0, 9, 23, 59))).toBe('2026-01-09');
  });

  it('记下以后当天算点过，第二天不算；别的版本不算', () => {
    const store = memStore();
    rememberLater('2.5.0.4', NOW, store);
    expect(laterToday('2.5.0.4', NOW, store)).toBe(true);
    expect(laterToday('2.5.0.4', new Date(2026, 11, 6, 0, 1), store)).toBe(
      false,
    );
    expect(laterToday('2.5.0.5', NOW, store)).toBe(false);
  });

  it('只留今天的记录，前几天的顺手清掉', () => {
    const store = memStore({
      [LATER_KEY]: JSON.stringify({ '2.5.0.2': '2026-12-01' }),
    });
    rememberLater('2.5.0.4', NOW, store);
    expect(JSON.parse(store.map.get(LATER_KEY)!)).toEqual({
      '2.5.0.4': '2026-12-05',
    });
  });

  it('本地存的东西坏了、存不进去（隐私模式）：不报错', () => {
    const bad = memStore({ [LATER_KEY]: '{坏了' });
    expect(laterToday('2.5.0.4', NOW, bad)).toBe(false);
    const full = {
      getItem: () => null,
      setItem: () => {
        throw new Error('QuotaExceededError');
      },
    };
    expect(() => rememberLater('2.5.0.4', NOW, full)).not.toThrow();
  });
});

describe('检查结果值不值得弹', () => {
  it('有新版本、能直升、没人在升、不是已经升完等重启：弹', () => {
    expect(worthNotice(check())).toBe(true);
  });

  it.each([
    ['没配更新服务器', check({}, { enabled: false })],
    ['没有新版本', check({ has_update: false })],
    ['没激活授权码、被更新服务器拒绝（info 为空）', check({}, { info: null })],
    ['版本过低不能直升', check({ blocked: true })],
    ['有人正在升级', check({}, { running: true })],
    [
      '已经升到这个版本、在等重启',
      check(
        {},
        {
          last: {
            at: '2026-12-05 09:10:00',
            backup: '/opt/smart/smart.bak-20261205-091000',
            message: '升级完成，请重启服务生效',
            ok: true,
            version: '2.5.0.4',
          },
        },
      ),
    ],
  ])('%s：不弹', (_why, d) => {
    expect(worthNotice(d)).toBe(false);
  });

  it('上次升级失败了（版本还是旧的）：照弹', () => {
    expect(
      worthNotice(
        check(
          {},
          {
            last: {
              at: '2026-12-05 09:10:00',
              backup: '',
              message: '下载失败',
              ok: false,
              version: '2.5.0.4',
            },
          },
        ),
      ),
    ).toBe(true);
  });
});

describe('进后台时要不要弹', () => {
  it('都满足：先问角标再问检查，返回检查结果', async () => {
    const d = deps();
    const r = await pickNotice(d);
    expect(r?.info?.version).toBe('2.5.0.4');
    expect(d.badge).toHaveBeenCalledTimes(1);
    expect(d.check).toHaveBeenCalledTimes(1);
  });

  it('没有升级权限：不弹，也不去问接口', async () => {
    const d = deps({ can: vi.fn(() => false) });
    expect(await pickNotice(d)).toBeNull();
    expect(d.badge).not.toHaveBeenCalled();
    expect(d.check).not.toHaveBeenCalled();
  });

  it('就在在线更新页上：不弹，也不去问接口', async () => {
    const d = deps({ path: '/sys/update' });
    expect(await pickNotice(d)).toBeNull();
    expect(d.badge).not.toHaveBeenCalled();
  });

  it('角标说没有新版本：不去问检查（检查每次都要连授权服务器）', async () => {
    const d = deps({
      badge: vi.fn(async () => badge({ product_update: false })),
    });
    expect(await pickNotice(d)).toBeNull();
    expect(d.check).not.toHaveBeenCalled();
  });

  it('这个版本今天点过稍后处理：不弹，也不去问检查', async () => {
    const store = memStore();
    rememberLater('2.5.0.4', NOW, store);
    const d = deps({ store });
    expect(await pickNotice(d)).toBeNull();
    expect(d.check).not.toHaveBeenCalled();
  });

  it('昨天点过稍后处理：今天照弹', async () => {
    const store = memStore();
    rememberLater('2.5.0.4', new Date(2026, 11, 4, 18), store);
    expect(await pickNotice(deps({ store }))).not.toBeNull();
  });

  it('点过稍后的是旧版本、现在又出了新版本：照弹', async () => {
    const store = memStore();
    rememberLater('2.5.0.3', NOW, store);
    expect(await pickNotice(deps({ store }))).not.toBeNull();
  });

  it('角标的缓存比检查结果旧（角标说 2.5.0.4，检查出 2.5.0.5）：按检查出的版本看今天点没点过', async () => {
    const store = memStore();
    rememberLater('2.5.0.5', NOW, store);
    const d = deps({
      check: vi.fn(async () => check({ version: '2.5.0.5' })),
      store,
    });
    expect(await pickNotice(d)).toBeNull();
  });

  it('角标或检查出错：不弹、不报错', async () => {
    expect(
      await pickNotice(
        deps({
          badge: vi.fn(async () => {
            throw new Error('网络错误');
          }),
        }),
      ),
    ).toBeNull();
    expect(
      await pickNotice(
        deps({
          check: vi.fn(async () => {
            throw new Error('连接更新服务器失败');
          }),
        }),
      ),
    ).toBeNull();
  });

  it('检查结果不能升（版本过低、正在升级）：不弹', async () => {
    expect(
      await pickNotice(
        deps({ check: vi.fn(async () => check({ blocked: true })) }),
      ),
    ).toBeNull();
    expect(
      await pickNotice(
        deps({ check: vi.fn(async () => check({}, { running: true })) }),
      ),
    ).toBeNull();
  });
});

describe('弹窗交代给在线更新页要做的事（只取一次、过一会儿作废）', () => {
  it('交代了就能取到，取一次就清掉', () => {
    setUpdateIntent('upgrade', 1000);
    expect(updateIntent.value?.kind).toBe('upgrade');
    expect(takeUpdateIntent(2000)).toBe('upgrade');
    expect(takeUpdateIntent(2000)).toBe('');
  });

  it('交代了半天没去成（比如路由被拦了）：一分钟以后作废，免得哪天打开在线更新页突然弹确认', () => {
    setUpdateIntent('upgrade', 1000);
    expect(takeUpdateIntent(1000 + 61_000)).toBe('');
    setUpdateIntent('log', 1000);
    expect(takeUpdateIntent(1000 + 59_000)).toBe('log');
  });
});
