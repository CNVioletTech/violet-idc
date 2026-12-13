import type { Activity } from '#/api/activity';
import type { Instance } from '#/api/instance';

import { t } from '#/console/i18n';

import { actionText, expireHint } from './parts/shared';

/**
 * 实例列表、操作记录、产品线总览几页共用的几句「按当前语言写出来」的话。
 * parts/shared.ts 和 api/activity.ts 给的是中文原文（后台页面、单测也在用），这里照同一套规矩按语言写。
 */

/**
 * 同一个中文词在这几页是另一个意思时（「系统」在实例页是操作系统，在操作记录里是操作人），
 * 英文不能共用一条：词表里另记一条 'inst:原文'，先查它，没有再照常查。中文下都按原文显示。
 */
export function lt(text: string) {
  const key = `inst:${text}`;
  const own = t(key);
  return own === key ? t(text) : own;
}

/**
 * 一条操作记录的操作名（总览首页、产品线总览、操作记录页用；实例详情用的是同一张表 actionText）。
 *
 * 先按前端的动作表写（parts/shared.ts 的 ACTION_TEXT）：和实例详情的叫法一样，救援分得出进 / 出，英文也有词条。
 * 表里没有的动作再用后端给的名字（action_label，过一遍词表）；后端也没有名字时它给回来的就是动作码本身，
 * 这时不露动作码以外的东西，原样显示。早先这几页直接显示 action_label，后端没收录的动作（修改备注、硬关机）
 * 就成了 customer-note.update 这样的动作码。
 */
export function activityAction(
  a: Pick<Activity, 'action' | 'action_label'> & {
    params?: null | Record<string, unknown>;
  },
) {
  const own = actionText(a.action, undefined, a.params, t);
  if (own !== a.action) return own;
  const label = a.action_label?.trim();
  return label ? t(label) : own;
}

/** 操作人要用到的几样：跨实例操作记录的 actor、实例详情操作记录的 actor_* 都能凑出来 */
export interface ActorLike {
  id?: number;
  name?: string;
  type?: string;
}

/**
 * 操作人。后端没给名字时按类型写（和 api/activity.ts 的 actorText 同一套规矩）：
 * 客户自己做的写「本账号」（带了用户 ID 的写「用户 #ID」），访问密钥、平台、系统各写各的。
 */
export function actorName(a: Activity) {
  return actorOf(a.actor ?? {});
}

/** 同上，直接给操作人那几样（实例详情的操作记录用：接口给的是 actor_type / actor_id / actor_name） */
export function actorOf(actor: ActorLike) {
  const name = actor.name?.trim();
  // 后端有时把类型的叫法直接当名字给回来（「访问密钥」「系统」）：词表里有的按当前语言，真名字按原样
  if (name) return lt(name);
  switch (actor.type) {
    case 'admin': {
      return t('平台管理员');
    }
    case 'openapi': {
      return t('访问密钥');
    }
    case 'user': {
      return actor.id ? t('用户 #{id}', { id: actor.id }) : t('本账号');
    }
    default: {
      return lt('系统');
    }
  }
}

/** 到期小标签上的字：出不出、哪一种颜色、怎么写都由 parts/shared.ts 的 expireHint 定，这里只是把当前语言传进去 */
export function expireHintText(it: Instance) {
  return expireHint(it, t)?.text ?? '';
}
