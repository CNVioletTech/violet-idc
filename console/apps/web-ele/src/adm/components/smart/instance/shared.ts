/**
 * 实例运维页签共用的小工具（从 instance-detail 页面搬出来）。
 */
import { watch } from 'vue';

/** Unix 秒 → 本地时间串 */
export const unixTime = (t: number) =>
  t ? new Date(t * 1000).toLocaleString('zh-CN', { hour12: false }) : '-';

/** 字节数 → 人类可读 */
export const fmtBytes = (n: number) => {
  if (!n) return '-';
  const u = ['B', 'KB', 'MB', 'GB', 'TB'];
  let v = n,
    i = 0;
  while (v >= 1024 && i < u.length - 1) {
    v /= 1024;
    i++;
  }
  return `${v.toFixed(1)} ${u[i]}`;
};

/**
 * 页签惰性加载：父级 active 变为 true（或初始即为 true / 未传）时回调。
 * 回调里自己判断"数据为空才加载"，与原页面 watch(tab) 的口径一致：
 * 切回一个仍为空的页签会再试一次。
 */
export function useTabActivate(
  getActive: () => boolean | undefined,
  onActive: () => void
) {
  watch(
    getActive,
    (v) => {
      if (v !== false) onActive();
    },
    { immediate: true }
  );
}
