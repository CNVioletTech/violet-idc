import { ElMessage, ElMessageBox } from 'element-plus';

import { cancelOrder } from '#/api/billing';
import { t } from '#/console/i18n';
import { isOrderAlreadyPaid, prevPaymentPending } from '#/console/pay-pending';
import { voucherHold } from '#/console/voucher-hold';

/**
 * 取消一张待支付订单：先问一句，再取消。订单管理、付款页共用。
 *
 * 传过付款凭证、在等财务确认的，换一句话问：钱可能已经转出来了，取消以后财务的待确认收款里就没有这一笔了。
 *
 * 取消前后端先去查这单的付款（2.6.3.1）：
 *  - 60712 查不清：订单没动，弹框只给「稍后再试」（这里没有「继续用原来的方式」）；
 *  - 110007 其实已经付了：订单没取消，提示一句，回 paid，页面重新取一次看到「已支付」。
 * 两种都用页面自己的话（定稿 W1、W2），不用后端那句：后端 60712 给的是付款页那句通用的
 * 「…或继续用原来的方式付款」，和这里只有「稍后再试」对不上；110007 给的「订单已支付」没说订单没取消。
 * 别的失败请求层已经提示了。
 */
export async function askCancelOrder(o: {
  extra?: unknown;
  id: number;
  order_no: string;
  status: number;
}): Promise<'' | 'cancelled' | 'paid'> {
  const waiting = voucherHold(o) !== null;
  try {
    await ElMessageBox.confirm(
      waiting
        ? t(
            '订单 {no} 已经提交过付款凭证。钱已经转出的话，请不要取消，等财务确认；取消后不能恢复，转出的钱要联系客服退回。',
            { no: o.order_no },
          )
        : t('取消订单 {no}？取消后不能恢复，要买得重新下单。', {
            no: o.order_no,
          }),
      t('取消订单'),
      {
        cancelButtonText: t('不取消'),
        confirmButtonText: t('取消订单'),
        // 等确认的不让回车直接点中「取消订单」
        autofocus: !waiting,
        type: 'warning',
      },
    );
  } catch {
    return '';
  }
  try {
    await cancelOrder(o.id);
    ElMessage.success(t('订单已取消'));
    return 'cancelled';
  } catch (error) {
    if (prevPaymentPending(error, [])) {
      ElMessageBox.alert(
        t('这张订单的付款还在确认中，暂时不能取消，请稍后再试'),
        t('取消订单'),
        { confirmButtonText: t('稍后再试'), type: 'warning' },
      ).catch(() => {});
    } else if (isOrderAlreadyPaid(error)) {
      ElMessage.info(t('这张订单已经付过了，没有取消'));
      return 'paid';
    }
    return '';
  }
}
