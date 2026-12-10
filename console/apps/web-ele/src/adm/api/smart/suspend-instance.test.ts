import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 后台暂停实例的接口封装（待办 #100；后端 48330ceb，对接说明 delivery-frontend-api.md 4.8）。
 * POST /v1/admin/service-instances/:id/suspend 的请求体只带非空的字段：
 *  - reason = 管理员内部备注（后端写进管理员备注、会覆盖原来的，所以为空不传；只有空白也不传）；
 *  - customer_reason = 给客户看的说明（选填，最多 200 字，超了后端回 10003）。
 * 请求层换成假的，看实际发出去的请求体。两栏怎么变成请求体的纯函数用例在 admin/suspend-form.test.ts。
 */
const post = vi.hoisted(() => vi.fn());
const put = vi.hoisted(() => vi.fn());
vi.mock('@/utils/request', () => ({ default: { post, put } }));

const {
  adminSuspendInstance,
  adminTerminateInstance,
  adminUnsuspendInstance,
  adminUpdateSuspendReason
} = await import('./finance');

describe('接口封装 adminSuspendInstance(id, 内部备注?, 给客户看的说明?)', () => {
  beforeEach(() => {
    post.mockReset();
    post.mockResolvedValue({ data: { code: 0, data: {} } });
  });
  const sent = () => post.mock.calls.at(-1)!;

  it('什么都不填：请求体是空对象', async () => {
    await adminSuspendInstance(7);
    expect(sent()).toEqual(['/v1/admin/service-instances/7/suspend', {}]);
  });

  it('两栏各进各的字段', async () => {
    await adminSuspendInstance(7, '内部：涉嫌滥用', '请联系客服');
    expect(sent()).toEqual([
      '/v1/admin/service-instances/7/suspend',
      { customer_reason: '请联系客服', reason: '内部：涉嫌滥用' },
    ]);
  });

  it('只填给客户看的说明：请求体里没有 reason', async () => {
    await adminSuspendInstance(7, '', '请联系客服');
    expect(sent()[1]).toEqual({ customer_reason: '请联系客服' });
    await adminSuspendInstance(7, '  ', '请联系客服');
    expect(sent()[1]).toEqual({ customer_reason: '请联系客服' });
  });

  it('回包带 notice（上游没当场同步上）照旧交给页面', async () => {
    const notice = {
      reason: '上游超时',
      remote_sync: 'retrying',
      task_id: 31,
      verb: 'suspend',
      verb_label: '暂停',
    };
    post.mockResolvedValue({ data: { code: 0, data: { notice } } });
    expect(await adminSuspendInstance(7)).toEqual(notice);
  });

  it('失败时带着后端的业务码（10003 = 给客户看的说明超长）', async () => {
    post.mockResolvedValue({
      data: { code: 10_003, message: '请求参数错误', success: false },
    });
    await expect(adminSuspendInstance(7, '', '字'.repeat(201))).rejects.toMatchObject({
      code: 10_003,
      message: '请求参数错误',
    });
  });

  it('恢复、终止的请求体没变', async () => {
    await adminUnsuspendInstance(7);
    expect(sent()).toEqual(['/v1/admin/service-instances/7/unsuspend', {}]);
    await adminTerminateInstance(7, '管理员终止');
    expect(sent()).toEqual([
      '/v1/admin/service-instances/7/terminate',
      { reason: '管理员终止' },
    ]);
  });
});

/**
 * 暂停以后改「给客户看的说明」（后端 77906c01，对接说明 4.8）：
 * PUT /v1/admin/service-instances/:id/suspend-reason {"customer_reason": "…"}，字段必须带，空串 = 恢复默认说明；
 * 成功回 data.suspend_reason（客户现在看到的说明）。只改说明：不调暂停接口、不带 reason。
 */
describe('接口封装 adminUpdateSuspendReason(id, 给客户看的说明)', () => {
  beforeEach(() => {
    post.mockReset();
    put.mockReset();
    put.mockResolvedValue({
      data: { code: 0, data: { suspend_reason: '机房割接，今晚 22 点恢复' } }
    });
  });
  const sent = () => put.mock.calls.at(-1)!;

  it('PUT 到 suspend-reason，请求体只有 customer_reason（去掉首尾空白），返回客户现在看到的说明', async () => {
    const now = await adminUpdateSuspendReason(7, ' 机房割接，今晚 22 点恢复 ');
    expect(sent()).toEqual([
      '/v1/admin/service-instances/7/suspend-reason',
      { customer_reason: '机房割接，今晚 22 点恢复' }
    ]);
    expect(now).toBe('机房割接，今晚 22 点恢复');
    // 只改说明：不会去调暂停接口
    expect(post).not.toHaveBeenCalled();
  });

  it('清空：字段照样带着，值是空串（后端按空串恢复默认说明）', async () => {
    put.mockResolvedValue({
      data: {
        code: 0,
        data: { suspend_reason: '管理员已暂停这台实例，请联系客服' }
      }
    });
    const now = await adminUpdateSuspendReason(7, '   ');
    expect(sent()[1]).toEqual({ customer_reason: '' });
    expect(now).toBe('管理员已暂停这台实例，请联系客服');
  });

  it('失败时带着后端的业务码：60524 没在暂停中、60501 不存在、10003 参数不对、60503 写库失败', async () => {
    for (const [code, message] of [
      [60_524, '服务实例未处于暂停状态'],
      [60_501, '服务实例不存在'],
      [10_003, '请求参数错误'],
      [60_503, '服务实例更新失败']
    ] as const) {
      put.mockResolvedValue({ data: { code, message } });
      await expect(adminUpdateSuspendReason(7, '改一下')).rejects.toMatchObject(
        { code, message }
      );
    }
  });

  it('回包里没有 suspend_reason（不该发生）：返回空串，不报错', async () => {
    put.mockResolvedValue({ data: { code: 0, data: {} } });
    expect(await adminUpdateSuspendReason(7, '改一下')).toBe('');
  });
});
