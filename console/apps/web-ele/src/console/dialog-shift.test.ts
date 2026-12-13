import { afterEach, describe, expect, it } from 'vitest';

import { keepHeaderOnDialog, lockGap } from './dialog-shift';

/** 假装 body 被 Element Plus 收窄到 width 像素宽 */
function fakeBody(cls: string, width: number) {
  document.body.className = cls;
  document.body.getBoundingClientRect = () => ({ width }) as DOMRect;
  return document.body;
}

afterEach(() => {
  document.body.className = '';
  document.body.innerHTML = '';
});

describe('弹窗打开时顶栏不往右挪', () => {
  it('锁滚动、body 被收窄时，差的就是滚动条的宽度（Element Plus 的弹窗）', () => {
    expect(lockGap(fakeBody('el-popup-parent--hidden', 1425), 1440)).toBe(15);
    expect(
      lockGap(fakeBody('x el-message-box-parent--hidden y', 1425), 1440),
    ).toBe(15);
  });

  it('没锁、没有滚动条、差得离谱的都不动', () => {
    expect(lockGap(fakeBody('', 1425), 1440)).toBe(0);
    expect(lockGap(fakeBody('el-popup-parent--hidden', 1440), 1440)).toBe(0);
    expect(lockGap(fakeBody('el-popup-parent--hidden', 900), 1440)).toBe(0);
    // 别的带 hidden 的类不算
    expect(lockGap(fakeBody('my-parent--hidden', 1425), 1440)).toBe(0);
  });

  it('锁上给固定的顶栏补右边距，解锁去掉；Vben 自己补过的、不固定的不碰', async () => {
    const bar = document.createElement('div');
    bar.className = '_scroll__fixed_';
    bar.style.position = 'fixed';
    // 没开固定顶栏的（跟着 body 走）：不补
    const flow = document.createElement('div');
    flow.className = '_scroll__fixed_';
    const other = document.createElement('div');
    other.className = '_scroll__fixed_';
    other.style.position = 'fixed';
    other.style.paddingRight = '15px';
    document.body.append(bar, flow, other);
    Object.defineProperty(window, 'innerWidth', {
      configurable: true,
      value: 1440,
    });
    fakeBody('', 1440);
    const stop = keepHeaderOnDialog();
    expect(bar.style.paddingRight).toBe('');

    fakeBody('el-popup-parent--hidden', 1425);
    await new Promise((r) => setTimeout(r, 0));
    expect(bar.style.paddingRight).toBe('15px');
    expect(bar.style.transition).toBe('none');
    expect(flow.style.paddingRight).toBe('');
    expect(other.dataset.lockGap).toBeUndefined();

    fakeBody('', 1440);
    await new Promise((r) => setTimeout(r, 0));
    expect(bar.style.paddingRight).toBe('');
    expect(other.style.paddingRight).toBe('15px');
    stop();
  });
});
