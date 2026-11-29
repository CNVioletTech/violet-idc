/**
 * 图表的配色。浅色和深色各一份，交给 echarts 当主题用。
 * 色板从主色蓝起，相邻两色色相错开，深色下整体提亮一档。
 */
const PALETTE = [
  '#3b6cf6',
  '#2bb673',
  '#f5a623',
  '#ef5b5b',
  '#8e63f0',
  '#16b6c7',
  '#f07a3c',
  '#7a8aa3',
];
const PALETTE_DARK = [
  '#6b93ff',
  '#4fd093',
  '#ffc15a',
  '#ff8080',
  '#ab8bff',
  '#45d2e0',
  '#ff9a66',
  '#9aa8bf',
];

function theme(dark: boolean) {
  const text = dark ? '#c9cdd4' : '#4e5969';
  const sub = dark ? '#8a9099' : '#86909c';
  const line = dark ? '#3a3f47' : '#e5e6eb';
  const axis = {
    axisLabel: { color: sub },
    axisLine: { lineStyle: { color: line } },
    axisTick: { lineStyle: { color: line } },
    splitLine: { lineStyle: { color: line, type: 'dashed' } },
  };
  return {
    backgroundColor: 'transparent',
    categoryAxis: { ...axis, splitLine: { show: false } },
    color: dark ? PALETTE_DARK : PALETTE,
    legend: { textStyle: { color: text } },
    textStyle: { color: text },
    timeAxis: axis,
    title: { subtextStyle: { color: sub }, textStyle: { color: text } },
    tooltip: {
      backgroundColor: dark ? '#23262b' : '#fff',
      borderColor: line,
      textStyle: { color: text },
    },
    valueAxis: axis,
  };
}

export const ChartTheme = theme(false);
export const ChartThemeDark = theme(true);
