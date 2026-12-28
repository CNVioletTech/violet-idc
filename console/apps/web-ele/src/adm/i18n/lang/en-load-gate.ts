/**
 * 「先取到，才能存」那一批页面公用的英文词条（utils/load-gate.ts、admin/load-gate-notice.vue），
 * 以及整份替换的保存「从有到空要确认」的确认框。词表按 glob 加载（admin/kit/i18n.ts）。
 * 各页面自己的新词条写在各自的 en-*.ts 里。
 */
export default {
  "数据没取到，不能保存": "The data failed to load, so it can't be saved",
  "重试": "Retry",
  "没有改动，不用保存": "Nothing changed, nothing to save",
};
