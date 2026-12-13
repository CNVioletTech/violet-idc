import type { Wording } from './pay-action';

import { plainWording } from './pay-action';

/**
 * 订单的「线下付款被驳回」提示（后端 2.6.0.0，对接说明 finance-frontend-api.md 2.4）。
 *
 * 客户选对公转账 / USDT 付款后要等财务确认；财务在审批中心驳回了，支付单关闭，订单还是「待支付」。
 * 以前客户只能去支付记录里翻到那一笔才知道被驳回了。现在订单详情（GET /v1/orders/:id）和订单列表
 * （GET /v1/orders 的每一项）都带 offline_payment_rejected：这张订单最近的一张支付单是被驳回关闭的
 * 线下付款单时给出单号、渠道、驳回原因，客户之后又发起了付款、订单已经付了都是 null。
 * 2.6.0.0 以前的后端没有这个字段，当作没有被驳回。
 */
export interface OfflineRejected {
  payment_id: number;
  /** offline 对公转账 / usdt */
  payment_method: string;
  payment_no: string;
  /** 管理员填的驳回原因 */
  reason: string;
  /** 驳回（关闭）时间，2026-12-08 21:30:00 */
  rejected_at: string;
}

const METHOD: Record<string, string> = {
  offline: '对公转账',
  usdt: 'USDT',
};

/** 驳回原因：去掉管理员自己写的句末标点（后面统一接句号） */
function reasonOf(reason: string) {
  return reason.trim().replace(/[。.．!！；;，,\s]+$/u, '');
}

/**
 * 给客户看的那一句；没有被驳回的线下付款（或订单不是待支付 / 已取消）返回空串。
 * 待支付：可以重新付款；已取消（没付上、超时取消了）：要重新下单。
 *
 * say：怎么把话写出来（console/pay-action.ts 的 Wording）。用户端的页面传 t，英文下就是英文；
 * 不传出来的是中文原文。每一种情况都是一整句，英文可以自己调语序。
 */
export function offlineRejectedText(
  order?: null | {
    offline_payment_rejected?: null | OfflineRejected;
    status: number;
  },
  say: Wording = plainWording,
): string {
  const r = order?.offline_payment_rejected;
  if (!order || !r || typeof r !== 'object') return '';
  if (order.status !== 0 && order.status !== 2) return '';
  // 被驳回的那一笔怎么称呼：线下付款（对公转账，PAY2026…）
  const method = METHOD[r.payment_method];
  const parts = [method ? say(method) : '', r.payment_no].filter(Boolean);
  const payment =
    parts.length > 0
      ? say('线下付款（{detail}）', { detail: parts.join(say('，')) })
      : say('线下付款');
  const reason = reasonOf(String(r.reason ?? ''));
  if (order.status === 0)
    return reason
      ? say('您提交的{payment}已被驳回：{reason}。可以重新付款，或联系客服。', {
          payment,
          reason,
        })
      : say('您提交的{payment}已被驳回。可以重新付款，或联系客服。', {
          payment,
        });
  return reason
    ? say(
        '您提交的{payment}已被驳回：{reason}。这张订单已取消，还需要的话请重新下单，或联系客服。',
        { payment, reason },
      )
    : say(
        '您提交的{payment}已被驳回。这张订单已取消，还需要的话请重新下单，或联系客服。',
        { payment },
      );
}
