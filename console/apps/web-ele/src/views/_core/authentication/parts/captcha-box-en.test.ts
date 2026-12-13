import { createApp, h, nextTick } from 'vue';

import { afterEach, describe, expect, it, vi } from 'vitest';

import { setClientLocale } from '#/console/i18n';

/**
 * 人机验证框在英文下出英文（第 2 步第 3 批）。测试库没开人机验证，真页面上看不到，用这份单测守着：
 * 后端出题的图形验证码、点选题、题目取不到、没配置四种样子。题面的提示语（prompt）是后端按请求头的语言给的，不在这里。
 */
const getCaptchaChallenge = vi.fn();
vi.mock('#/api/auth', () => ({
  getCaptchaChallenge: () => getCaptchaChallenge(),
}));

async function mount(config: Record<string, unknown>) {
  const { default: CaptchaBox } = await import('./captcha-box.vue');
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(CaptchaBox, { config } as never) });
  app.mount(el);
  for (let i = 0; i < 5; i++) await nextTick();
  await new Promise((r) => setTimeout(r));
  await nextTick();
  return { app, el };
}

afterEach(async () => {
  document.body.innerHTML = '';
  getCaptchaChallenge.mockReset();
  await setClientLocale('zh_CN');
});

describe('人机验证框：英文', () => {
  it('图形验证码：输入框的提示、换一张的说明是英文', async () => {
    await setClientLocale('en');
    getCaptchaChallenge.mockResolvedValue({
      id: 'c1',
      image: 'x',
      kind: 'text',
    });
    const { el } = await mount({ mode: 'challenge', provider: 'image' });
    const input = el.querySelector('input')!;
    expect(input.getAttribute('placeholder')).toBe(
      'Enter the characters in the image',
    );
    expect(input.getAttribute('aria-label')).toBe('Verification code');
    expect(el.querySelector('.cb-img')!.getAttribute('aria-label')).toBe(
      'Hard to read? Get another image',
    );
  });

  it('点选题：重选、换一张是英文', async () => {
    await setClientLocale('en');
    getCaptchaChallenge.mockResolvedValue({
      id: 'c2',
      image: 'x',
      kind: 'click',
      prompt: 'Click: A B',
    });
    const { el } = await mount({ mode: 'challenge', provider: 'click' });
    const text = el.textContent ?? '';
    expect(text).toContain('Clear');
    expect(text).toContain('New image');
    expect(text).toContain('Click: A B');
  });

  it('题目取不到：重试的话是英文', async () => {
    await setClientLocale('en');
    getCaptchaChallenge.mockRejectedValue(new Error('down'));
    const { el } = await mount({ mode: 'challenge', provider: 'image' });
    expect(el.textContent).toContain(
      'Could not load the captcha. Click to retry',
    );
  });

  it('没配置：英文；中文下还是原来那句', async () => {
    await setClientLocale('en');
    const en = await mount({ mode: 'widget', provider: '' });
    expect(en.el.textContent).toContain(
      'The captcha is not set up. Please contact support',
    );
    en.app.unmount();
    await setClientLocale('zh_CN');
    const zh = await mount({ mode: 'widget', provider: '' });
    expect(zh.el.textContent).toContain('人机验证没有配置，请联系客服');
  });
});
