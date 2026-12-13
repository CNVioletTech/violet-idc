import { t } from '#/console/i18n';

/**
 * 同一个中文词在别的页面是另一个意思时用的 t()：「正常」在邮箱列表里是邮箱状态（Active），
 * 在服务状态页是「运行正常」（Operational）；「标题」在工单里是 Subject，在文档、合同里是 Title。
 * 这类词在词表里另记一条 '<场合>:原文'（console/lang/en-support.ts、en-account.ts 里），
 * 这里先查它，没有再照常查。中文下两种都按原文显示。和域名那边的 dt() 是同一个做法。
 */
export function alt(scope: 'doc' | 'icp' | 'status', text: string) {
  const key = `${scope}:${text}`;
  const own = t(key);
  return own === key ? t(text) : own;
}
