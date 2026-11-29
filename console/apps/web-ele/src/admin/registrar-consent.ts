import { ElMessageBox } from 'element-plus';

import request from '#/adm/utils/request';

import { t } from './kit/i18n';

/**
 * 启用 / 停用一个插件，带上外部注册商插件的「证件外发」确认。
 *
 * 外部注册商插件会经手客户的实名证件（身份证、营业执照照片先发到插件自己的服务器，再转交注册商）。
 * 所以第一次启用前后端会拦下来（错误码 72114），要管理员看过说明、明确确认才放行；
 * 插件换了服务器地址，之前的确认作废，要重新确认。内置插件不走这一步。
 *
 * 插件管理页（src/adm/views/sys/plugins）的启停开关调这里，别的类型的插件行为不变。
 * 返回 false 表示管理员在确认框里点了取消，插件没有启用。
 */
const CODE_CONSENT_REQUIRED = 72_114;

async function post(url: string) {
  const res = await request.post(url, {});
  return res.data ?? {};
}

export async function setPluginEnabledWithConsent(
  name: string,
  enabled: boolean,
): Promise<boolean> {
  const url = `/v1/admin/plugins/${encodeURIComponent(name)}/${
    enabled ? 'enable' : 'disable'
  }`;
  let body = await post(url);
  if (body.code === 0) return true;
  if (!enabled || Number(body.code) !== CODE_CONSENT_REQUIRED)
    throw new Error(body.message || t('操作失败'));

  const consent = body.data?.consent ?? {};
  try {
    await ElMessageBox.confirm(
      // 说明由后端给（里面有插件服务器的地址），原样显示
      consent.notice ||
        t(
          '启用后，客户提交域名实名资料时，证件照片会发送到这个插件的服务器，再由它转交注册商。请确认你信任这个插件的提供方。',
        ),
      t('证件会发到该插件的服务器'),
      {
        cancelButtonText: t('先不启用'),
        confirmButtonText: t('我已了解，确认启用'),
        type: 'warning',
      },
    );
  } catch {
    return false;
  }
  const confirmed = await post(
    `/v1/admin/domain/registrars/${encodeURIComponent(name)}/consent`,
  );
  if (confirmed.code !== 0) throw new Error(confirmed.message || t('操作失败'));
  body = await post(url);
  if (body.code === 0) return true;
  throw new Error(body.message || t('操作失败'));
}
