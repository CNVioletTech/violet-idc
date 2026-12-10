import { describe, expect, it } from 'vitest';

import { editRisks, impactView } from './route-impact';

describe('编辑线路保存前要不要先确认（editRisks）', () => {
  const before = { allow_renew: true, retain_days: 7 as null | number };

  it('没碰续费、保留天数没变或改长：不用确认', () => {
    expect(
      editRisks(before, { allow_renew: true, retain_days: 7 }, 7),
    ).toBeNull();
    expect(
      editRisks(before, { allow_renew: true, retain_days: 30 }, 7),
    ).toBeNull();
    // 本来就关着续费，这次还是关着：不算「取消勾选」
    expect(
      editRisks(
        { allow_renew: false, retain_days: 7 },
        { allow_renew: false, retain_days: 7 },
        7,
      ),
    ).toBeNull();
    // 把续费打开
    expect(
      editRisks(
        { allow_renew: false, retain_days: 7 },
        { allow_renew: true, retain_days: 7 },
        7,
      ),
    ).toBeNull();
  });

  it('取消勾选续费：要确认', () => {
    expect(
      editRisks(before, { allow_renew: false, retain_days: 7 }, 7),
    ).toEqual({
      renewOff: true,
      retainFrom: 7,
      retainShorter: false,
      retainTo: 7,
    });
  });

  it('保留天数按实际用的天数比：线路没设 = 全站的', () => {
    // 7 → 1
    expect(
      editRisks(before, { allow_renew: true, retain_days: 1 }, 7),
    ).toMatchObject({ retainFrom: 7, retainShorter: true, retainTo: 1 });
    // 跟随全站（7）→ 单独设 3
    expect(
      editRisks(
        { allow_renew: true, retain_days: null },
        { allow_renew: true, retain_days: 3 },
        7,
      ),
    ).toMatchObject({ retainFrom: 7, retainShorter: true, retainTo: 3 });
    // 单独设 30 → 跟随全站（7）
    expect(
      editRisks(
        { allow_renew: true, retain_days: 30 },
        { allow_renew: true, retain_days: null },
        7,
      ),
    ).toMatchObject({ retainFrom: 30, retainShorter: true, retainTo: 7 });
    // 单独设 3 → 跟随全站（7）：变长，不用确认
    expect(
      editRisks(
        { allow_renew: true, retain_days: 3 },
        { allow_renew: true, retain_days: null },
        7,
      ),
    ).toBeNull();
    // 跟随全站 → 单独设成和全站一样：没变
    expect(
      editRisks(
        { allow_renew: true, retain_days: null },
        { allow_renew: true, retain_days: 7 },
        7,
      ),
    ).toBeNull();
  });

  it('这个构建里线路的保留天数不生效：改短也不用确认（改了没有影响）', () => {
    expect(
      editRisks(before, { allow_renew: true, retain_days: 1 }, 7, false),
    ).toBeNull();
    expect(
      editRisks(before, { allow_renew: false, retain_days: 1 }, 7, false),
    ).toMatchObject({ renewOff: true, retainShorter: false });
  });
});

describe('保存后要不要弹影响面（impactView）', () => {
  it('老后端不返回、notices 为空且没有实例会被终止：不弹', () => {
    expect(impactView(null)).toBeNull();
    expect(impactView()).toBeNull();
    expect(impactView({})).toBeNull();
    expect(impactView({ notices: [], will_terminate: 0 })).toBeNull();
    expect(impactView({ notices: ['', '  '], will_terminate: 0 })).toBeNull();
  });

  it('有提示、没有实例会被终止：警告', () => {
    expect(
      impactView({ notices: ['改了上游参数'], will_terminate: 0 }),
    ).toEqual({
      danger: false,
      notices: ['改了上游参数'],
      willTerminate: 0,
    });
  });

  it('有实例会被终止：醒目；后端没给整句提示时也要弹', () => {
    expect(
      impactView({ notices: ['3 台会被终止'], will_terminate: 3 }),
    ).toEqual({ danger: true, notices: ['3 台会被终止'], willTerminate: 3 });
    expect(impactView({ will_terminate: 2 })).toEqual({
      danger: true,
      notices: [],
      willTerminate: 2,
    });
  });
});
