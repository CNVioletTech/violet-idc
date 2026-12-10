/**
 * 首页装修 → 官网商品 →「分类说明」存之前规整一下。
 *
 * 分类说明是多行的：第一行是一句话说明，第二行起每行一条要点，显示在官网的分类介绍卡上
 * （官网只取前 3 条；多写的不在这里删，以后端为准）。
 * 规整：换行统一成 \n，每行去掉首尾空白，空行丢掉。全是空白时返回空串（保存时当没填）。
 */
export function normalizeTagline(text: unknown): string {
  if (typeof text !== 'string') return '';
  return text
    .split(/\r\n|\r|\n/)
    .map((line) => line.trim())
    .filter(Boolean)
    .join('\n');
}
