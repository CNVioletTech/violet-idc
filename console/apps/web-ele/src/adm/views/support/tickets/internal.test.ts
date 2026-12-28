import { describe, expect, it } from 'vitest';

import { isInternalTicket } from './internal';

describe('后台工单：是不是平台内部单', () => {
  it('related_type 以 internal: 开头的是内部单', () => {
    expect(isInternalTicket({ related_type: 'internal:health' })).toBe(true);
    expect(isInternalTicket({ related_type: 'internal:' })).toBe(true);
  });
  it('对照：客户提的单、关联到实例或订单的单不是', () => {
    expect(isInternalTicket({ related_type: '' })).toBe(false);
    expect(isInternalTicket({ related_type: 'instance' })).toBe(false);
    expect(isInternalTicket({ related_type: 'order' })).toBe(false);
    // 不拿别的字段猜：只是名字里带 internal 的不算
    expect(isInternalTicket({ related_type: 'my-internal:x' })).toBe(false);
  });
  it('没有这个字段、还没取到工单：不算', () => {
    expect(isInternalTicket({})).toBe(false);
    expect(isInternalTicket(null)).toBe(false);
    expect(isInternalTicket(undefined)).toBe(false);
    expect(isInternalTicket({ related_type: null })).toBe(false);
  });
});
