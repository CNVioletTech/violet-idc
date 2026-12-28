import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 数据导入「确认导入」这一步发什么、失败时带回什么。
 * 请求客户端用假的，只看交给后端的内容和抛出来的错误。
 */
const post = vi.hoisted(() => vi.fn());
vi.mock('@/utils/request', () => ({ default: { post } }));

const { importConfirm } = await import('@/api/smart/admin-system');

beforeEach(() => post.mockReset());

describe('数据导入：确认导入的请求', () => {
  it('带上每一行在 Excel 里的行号，和数据逐条对应', async () => {
    post.mockResolvedValue({
      data: { code: 0, data: { errors: [], fail_count: 0, success_count: 2 } },
    });
    await importConfirm(1, [{ name: 'a' }, { name: 'b' }], 5, [2, 4]);
    expect(post).toHaveBeenCalledWith('/v1/admin/data/import', {
      data: JSON.stringify([{ name: 'a' }, { name: 'b' }]),
      row_numbers: [2, 4],
      template_id: 1,
      tenant_id: 5,
    });
  });

  it('一行都没写进去（60009）：错误里带着行数和明细，不只是一句话', async () => {
    post.mockResolvedValue({
      data: {
        code: 60_009,
        data: { errors: ['第 2 行: 数据重复'], fail_count: 1, success_count: 0 },
        message: '没有导入任何数据：1 行都没写进去，第 2 行: 数据重复',
      },
    });
    const error: any = await importConfirm(1, [{ name: 'a' }], undefined, [
      2,
    ]).catch((error_) => error_);
    expect(error).toBeInstanceOf(Error);
    expect(error.message).toContain('没有导入任何数据');
    expect(error.data).toEqual({
      errors: ['第 2 行: 数据重复'],
      fail_count: 1,
      success_count: 0,
    });
  });

  it('对照：没有行号时照旧能提交（不带 row_numbers）', async () => {
    post.mockResolvedValue({
      data: { code: 0, data: { errors: [], fail_count: 0, success_count: 1 } },
    });
    await importConfirm(1, [{ name: 'a' }]);
    expect(post.mock.calls[0]?.[1]).toEqual({
      data: JSON.stringify([{ name: 'a' }]),
      template_id: 1,
    });
  });
});
