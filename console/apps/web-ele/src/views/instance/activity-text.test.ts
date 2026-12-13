import { describe, expect, it, vi } from 'vitest';

// t 把 {占位符} 填上、原文照出，前后加【】好认出「过了 t」；'inst:原文' 这种另记的词条当作没有（原样返回）
vi.mock('#/console/i18n', () => ({
  t: (text: string, params?: Record<string, number | string>) =>
    text.startsWith('inst:')
      ? text
      : `【${
          params
            ? text.replaceAll(/\{(\w+)\}/g, (m, k: string) =>
                k in params ? String(params[k]) : m,
              )
            : text
        }】`,
}));

const { activityAction, actorOf } = await import('./activity-text');

describe('操作记录的操作名（总览、产品线总览、操作记录页）', () => {
  it('前端动作表里有的按表写，不管后端给的名字是什么', () => {
    // 后端的叫法和实例详情不一样的：以前端这张表为准，几页叫法一致
    expect(
      activityAction({
        action: 'console.read',
        action_label: '打开远程控制台',
      }),
    ).toBe('【远程登录】');
    // 后端没收录、把动作码当名字给回来的（走查问题 5）
    expect(
      activityAction({
        action: 'customer-note.update',
        action_label: 'customer-note.update',
      }),
    ).toBe('【修改备注】');
    expect(
      activityAction({
        action: 'power.hard_stop',
        action_label: 'power.hard_stop',
      }),
    ).toBe('【硬关机】');
  });

  it('救援按参数分进 / 出；没有参数写「救援系统」', () => {
    const base = { action: 'rescue', action_label: '救援模式' };
    expect(activityAction({ ...base, params: { action: 'enter' } })).toBe(
      '【进入救援系统】',
    );
    expect(activityAction({ ...base, params: { action: 'exit' } })).toBe(
      '【退出救援系统】',
    );
    expect(activityAction({ ...base, params: {} })).toBe('【救援系统】');
    expect(activityAction(base)).toBe('【救援系统】');
  });

  it('插件动作、上游回调不露键名', () => {
    expect(
      activityAction({
        action: 'actions.traffic_packages',
        action_label: 'actions.traffic_packages',
      }),
    ).toBe('【扩展操作】');
    expect(
      activityAction({
        action: 'webhook:instance.failed',
        action_label: 'webhook:instance.failed',
      }),
    ).toBe('【上游通知】');
  });

  it('表里没有的动作：后端给了名字用它（过词表），没给就是动作码', () => {
    expect(
      activityAction({ action: 'disks.resize', action_label: '扩容磁盘' }),
    ).toBe('【扩容磁盘】');
    expect(
      activityAction({ action: 'disks.resize', action_label: 'disks.resize' }),
    ).toBe('【disks.resize】');
    expect(activityAction({ action: 'disks.resize', action_label: '' })).toBe(
      'disks.resize',
    );
  });
});

describe('操作人（实例详情的操作记录和产品线操作记录同一套写法）', () => {
  it('客户自己做的、没记名字：本账号 / 用户 #ID，不写「系统」', () => {
    expect(actorOf({ name: '', type: 'user' })).toBe('【本账号】');
    expect(actorOf({ id: 0, name: '', type: 'user' })).toBe('【本账号】');
    expect(actorOf({ id: 7, name: '', type: 'user' })).toBe('【用户 #7】');
  });

  it('别的类型各写各的；什么都没有才是系统', () => {
    expect(actorOf({ type: 'admin' })).toBe('【平台管理员】');
    expect(actorOf({ type: 'openapi' })).toBe('【访问密钥】');
    expect(actorOf({ type: 'system' })).toBe('【系统】');
    expect(actorOf({})).toBe('【系统】');
  });
});
