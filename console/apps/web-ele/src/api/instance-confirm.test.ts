import { beforeEach, describe, expect, it, vi } from 'vitest';

/** 重置密码、重装：后端没收到确认词就回「请求参数错误」，漏带的话客户点了永远失败 */
const http = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }));
vi.mock('#/api/request', () => ({ requestClient: http }));

const { reinstall, resetPassword } = await import('./instance');

describe('要带确认词的机器操作', () => {
  beforeEach(() => {
    http.post.mockReset();
  });

  it('重置密码', async () => {
    http.post.mockResolvedValue({ password: 'New12345' });
    expect(await resetPassword(5)).toBe('New12345');
    expect(http.post.mock.calls[0]?.[0]).toContain('/5/reset-password');
    expect(http.post.mock.calls[0]?.[1]).toEqual({ confirm: 'RESET' });
  });

  it('重装系统', async () => {
    http.post.mockResolvedValue({ access: { password: 'New12345' } });
    expect(await reinstall(5, '9001')).toBe('New12345');
    expect(http.post.mock.calls[0]?.[1]).toEqual({
      confirm: 'REINSTALL',
      image_id: '9001',
    });
  });
});
