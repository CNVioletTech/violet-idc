import { describe, expect, it } from 'vitest';

/**
 * 后台暂停实例的请求体（待办 #100；后端 48330ceb，对接说明 delivery-frontend-api.md 4.8）。
 * POST /v1/admin/service-instances/:id/suspend：
 *  - reason = 管理员内部备注，后端写进实例的管理员备注、会覆盖原来的，所以为空时不传；
 *  - customer_reason = 给客户看的说明，选填，去掉首尾空白后最多 200 个字，超了后端回 10003。
 * 字数按后端的算法数（字符，不是 UTF-16 码元）。
 * 接口封装（adminSuspendInstance）的用例在 adm/api/smart/suspend-instance.test.ts。
 */
import {
  CUSTOMER_REASON_DEFAULT,
  CUSTOMER_REASON_MAX,
  customerReasonTooLong,
  customReasonOf,
  reasonBody,
  reasonLength,
  suspendBody,
  suspendedByDownstream,
} from './suspend-form';

describe('暂停弹窗的两栏 → 请求体', () => {
  it('两栏都没填：空对象，什么都不传（不再有固定的「管理员操作」）', () => {
    expect(suspendBody()).toEqual({});
    expect(suspendBody('', '')).toEqual({});
    expect(suspendBody(null, undefined)).toEqual({});
  });

  it('只有空白也算没填：不传。后端不去空白，传了会把原来的管理员备注冲成空白', () => {
    expect(suspendBody('   ', ' \n\t ')).toEqual({});
  });

  it('只填内部备注：只带 reason', () => {
    expect(suspendBody('客户来电要求暂停')).toEqual({
      reason: '客户来电要求暂停',
    });
  });

  it('只填给客户看的说明：只带 customer_reason，不带 reason（原来的管理员备注不动）', () => {
    expect(suspendBody('', '机房割接，预计 12 月 6 日恢复')).toEqual({
      customer_reason: '机房割接，预计 12 月 6 日恢复',
    });
  });

  it('两栏都填：各进各的字段，首尾空白去掉，中间的换行留着', () => {
    expect(
      suspendBody(' 涉嫌滥用，工单 #812 ', '\n请联系客服处理\n工单里有说明 '),
    ).toEqual({
      customer_reason: '请联系客服处理\n工单里有说明',
      reason: '涉嫌滥用，工单 #812',
    });
  });
});

describe('给客户看的说明：最多 200 个字，和后端一样数', () => {
  it('上限是 200；没填时客户看到的那句和后端的标准文案一致', () => {
    expect(CUSTOMER_REASON_MAX).toBe(200);
    expect(CUSTOMER_REASON_DEFAULT).toBe('管理员已暂停这台实例，请联系客服');
  });

  it('正好 200 个字不算超，201 个字算超', () => {
    expect(customerReasonTooLong('字'.repeat(200))).toBe(false);
    expect(customerReasonTooLong('字'.repeat(201))).toBe(true);
  });

  it('首尾空白不算字数（后端先去空白再数）', () => {
    expect(reasonLength(`  ${'字'.repeat(200)}\n`)).toBe(200);
    expect(customerReasonTooLong(`  ${'字'.repeat(200)}\n`)).toBe(false);
  });

  it('一个表情算一个字（后端按字符数，不按 UTF-16 码元）', () => {
    expect(reasonLength('😀😀')).toBe(2);
    expect(customerReasonTooLong('😀'.repeat(200))).toBe(false);
    expect(customerReasonTooLong('😀'.repeat(201))).toBe(true);
  });

  it('没填：0 个字，不算超', () => {
    expect(reasonLength()).toBe(0);
    expect(reasonLength(null)).toBe(0);
    expect(customerReasonTooLong('')).toBe(false);
  });
});

/**
 * 暂停以后改「给客户看的说明」（后端 77906c01）：PUT /v1/admin/service-instances/:id/suspend-reason，
 * 请求体 {"customer_reason": "…"}，字段必须带；空串 = 去掉自己写的说明、恢复默认的那句。
 */
describe('「修改说明」的请求体', () => {
  it('customer_reason 一定带着，首尾空白去掉，中间的换行留着', () => {
    expect(reasonBody(' 机房割接\n今晚 22 点恢复 ')).toEqual({
      customer_reason: '机房割接\n今晚 22 点恢复',
    });
  });

  it('清空了也带着这个字段（空串 = 恢复默认说明）；只有空白等于清空', () => {
    expect(reasonBody('')).toEqual({ customer_reason: '' });
    expect(reasonBody('  \n ')).toEqual({ customer_reason: '' });
    expect(reasonBody()).toEqual({ customer_reason: '' });
    expect(reasonBody(null)).toEqual({ customer_reason: '' });
  });

  it('请求体里只有 customer_reason：不带 reason，管理员备注不会被碰', () => {
    expect(Object.keys(reasonBody('改一下'))).toEqual(['customer_reason']);
  });
});

describe('管理员自己写的那段说明（实例 extra.suspension.text）', () => {
  it('写过：取出来，去掉首尾空白', () => {
    expect(
      customReasonOf({
        extra: { suspension: { code: 'admin', text: ' 机房割接 ' } },
      }),
    ).toBe('机房割接');
  });

  it('没写过（只有原因分类）、没有记录、没有 extra、没有实例：空串', () => {
    expect(customReasonOf({ extra: { suspension: { code: 'overdue' } } })).toBe(
      '',
    );
    expect(customReasonOf({ extra: {} })).toBe('');
    expect(customReasonOf({ extra: null })).toBe('');
    expect(customReasonOf({})).toBe('');
    expect(customReasonOf(null)).toBe('');
    expect(customReasonOf()).toBe('');
  });

  it('形状不对（不是字符串）：当没写过', () => {
    expect(customReasonOf({ extra: { suspension: { text: 123 } } })).toBe('');
    expect(customReasonOf({ extra: { suspension: 'x' } })).toBe('');
  });
});

describe('是不是代理商自己停着的（extra.suspension.code = downstream）', () => {
  const extra = { suspension: { code: 'downstream' } };
  it('已暂停、原因是下游请求的：是', () => {
    expect(suspendedByDownstream({ extra, status: 2 })).toBe(true);
  });
  it('已经不在暂停中、别的原因停的、没有记录的：不是', () => {
    expect(suspendedByDownstream({ extra, status: 1 })).toBe(false);
    expect(suspendedByDownstream({ extra, status: 3 })).toBe(false);
    expect(
      suspendedByDownstream({
        extra: { suspension: { code: 'admin' } },
        status: 2,
      }),
    ).toBe(false);
    expect(suspendedByDownstream({ extra: null, status: 2 })).toBe(false);
    expect(suspendedByDownstream(null)).toBe(false);
  });
});
