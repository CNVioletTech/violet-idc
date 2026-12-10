<!--
  工作台的「业务版图」：世界地图，资源域所在的国家 / 地区按个数着色，鼠标移上去看名字和个数。

  地图数据是打包进来的（./world.json，来源和许可见 ./README.md），只在打开工作台时才加载，不向外部服务取。
  配色跟着主色走：没有资源域的国家是浅主色，有的按个数由浅到深；暗黑模式下同样是主色的透明度，不用写死的颜色。
-->
<template>
  <div class="bm">
    <v-chart
      v-if="ready"
      ref="chart"
      autoresize
      class="bm-chart"
      :option="option"
    />
    <div v-else class="bm-loading">{{ $t('加载中...') }}</div>
  </div>
</template>

<script lang="ts" setup>
  import { computed, onMounted, ref, shallowRef } from 'vue';

  import { preferences, usePreferences } from '@vben/preferences';

  import { registerMap, use } from 'echarts/core';
  import { LinesChart, MapChart } from 'echarts/charts';
  import {
    GeoComponent,
    TooltipComponent,
    VisualMapComponent,
  } from 'echarts/components';
  import { CanvasRenderer } from 'echarts/renderers';
  import VChart from 'vue-echarts';

  import { useI18n } from '#/admin/kit';

  use([
    CanvasRenderer,
    MapChart,
    LinesChart,
    GeoComponent,
    TooltipComponent,
    VisualMapComponent,
  ]);

  export interface MapDomain {
    name: string;
    online?: boolean;
    region?: string;
  }

  const props = defineProps<{ domains: MapDomain[] }>();
  const { locale, t } = useI18n();
  const { isDark } = usePreferences();

  interface Feature {
    properties: { en?: string; iso2?: string; iso3: string; name: string };
  }

  const ready = ref(false);
  const features = shallowRef<Feature[]>([]);
  const dashLines = shallowRef<number[][][]>([]);
  let registered = false;

  onMounted(async () => {
    const [world, dash] = await Promise.all([
      import('./world.json'),
      import('./cn-dash-lines.json'),
    ]);
    const geo = (world.default ?? world) as any;
    if (!registered) {
      registerMap('smart-world', geo);
      registered = true;
    }
    features.value = geo.features;
    dashLines.value = ((dash.default ?? dash) as any).features.map(
      (f: any) => f.geometry.coordinates,
    );
    ready.value = true;
  });

  /**
   * 资源域的 region 填什么都有：「中国」「China」「CN」「香港」「cn-hangzhou」「华东」「US」……
   * 能认出国家 / 地区的就落到地图上，认不出的只在右边的清单里。
   */
  const CHINA_WORDS = [
    '中国', '大陆', '内地', '华东', '华南', '华北', '华中', '西南', '西北', '东北',
    // 省级行政区
    '北京', '天津', '上海', '重庆', '河北', '山西', '辽宁', '吉林', '黑龙江', '江苏',
    '浙江', '安徽', '福建', '江西', '山东', '河南', '湖北', '湖南', '广东', '海南',
    '四川', '贵州', '云南', '陕西', '甘肃', '青海', '台湾', '内蒙古', '广西', '西藏',
    '宁夏', '新疆', '香港', '澳门',
    // 常见的机房城市
    '广州', '深圳', '杭州', '成都', '南京', '武汉', '西安', '青岛', '厦门', '宁波',
    '苏州', '郑州', '长沙', '福州', '济南', '合肥', '昆明', '贵阳', '乌兰察布',
    '张家口', '呼和浩特', '宿迁', '中卫', '庆阳', '韶关', '芜湖', '雅安',
  ];
  const aliases = computed(() => {
    const m = new Map<string, string>();
    for (const f of features.value) {
      const p = f.properties;
      for (const k of [p.name, p.en, p.iso2, p.iso3]) {
        if (k) m.set(k.toLowerCase(), p.name);
      }
    }
    for (const k of ['hk', 'hkg', 'mo', 'mac', 'tw', 'twn', 'hong kong', 'macau', 'taiwan']) {
      m.set(k, '中国');
    }
    return m;
  });
  function countryOf(region?: string): string {
    const r = (region || '').trim();
    if (!r) return '';
    const lower = r.toLowerCase();
    const hit = aliases.value.get(lower);
    if (hit) return hit;
    if (CHINA_WORDS.some((w) => r.includes(w))) return '中国';
    // 「cn-hangzhou」「us-west-1」「ap-hongkong」这类云厂商的地域代号
    const code = lower.split(/[-_\s]/)[0] ?? '';
    if (code === 'ap' && /hongkong|hk/.test(lower)) return '中国';
    return aliases.value.get(code) ?? '';
  }

  const counts = computed(() => {
    const m = new Map<string, number>();
    for (const d of props.domains) {
      const c = countryOf(d.region);
      if (c) m.set(c, (m.get(c) ?? 0) + 1);
    }
    return m;
  });

  /** 主色的 rgb，换主色、换深浅色时重新取 */
  const primaryRgb = computed(() => {
    void preferences.theme.colorPrimary;
    void isDark.value;
    const v = getComputedStyle(document.documentElement)
      .getPropertyValue('--el-color-primary')
      .trim();
    const m = v.match(/(\d+)[,\s]+(\d+)[,\s]+(\d+)/);
    if (m) return `${m[1]}, ${m[2]}, ${m[3]}`;
    const hex = v.replace('#', '');
    if (/^[\da-f]{6}$/i.test(hex)) {
      return [0, 2, 4].map((i) => Number.parseInt(hex.slice(i, i + 2), 16)).join(', ');
    }
    return '47, 84, 235';
  });
  const rgba = (a: number) => `rgba(${primaryRgb.value}, ${a})`;

  const nameOf = (name: string) => {
    if (locale.value !== 'en') return name;
    return features.value.find((f) => f.properties.name === name)?.properties.en || name;
  };

  const option = computed(() => {
    const dark = isDark.value;
    const data = [...counts.value.entries()].map(([name, value]) => ({ name, value }));
    const max = Math.max(3, ...data.map((d) => d.value));
    return {
      tooltip: {
        formatter: (p: any) =>
          p.value > 0
            ? `<b>${nameOf(p.name)}</b><br/>${t('资源域：{v1} 个', { v1: p.value })}`
            : nameOf(p.name),
        trigger: 'item',
      },
      visualMap: {
        inRange: { color: [rgba(dark ? 0.45 : 0.4), rgba(0.95)] },
        max,
        min: 1,
        outOfRange: { color: rgba(dark ? 0.16 : 0.13) },
        show: false,
        seriesIndex: 0,
      },
      geo: {
        emphasis: {
          itemStyle: { areaColor: rgba(dark ? 0.55 : 0.5) },
          label: { color: dark ? '#fff' : '#0a1e4a', show: true },
        },
        itemStyle: {
          areaColor: rgba(dark ? 0.16 : 0.13),
          borderColor: rgba(dark ? 0.55 : 0.45),
          borderWidth: 0.6,
        },
        // 按卡片的大小铺满（保持经纬比例），下面留一点给左下角的资源域清单
        bottom: 8,
        left: 8,
        right: 8,
        top: 8,
        map: 'smart-world',
        roam: false,
        selectedMode: false,
      },
      series: [
        {
          data,
          geoIndex: 0,
          map: 'smart-world',
          type: 'map',
        },
        {
          // 南海的断续线（随地图数据一起，见 ./README.md）
          coordinateSystem: 'geo',
          data: dashLines.value.map((coords) => ({ coords })),
          lineStyle: { color: rgba(0.8), width: 1 },
          polyline: true,
          silent: true,
          type: 'lines',
        },
      ],
    };
  });

  const chart = ref<InstanceType<typeof VChart>>();
  defineExpose({ resize: () => chart.value?.resize() });
</script>

<style scoped>
  .bm,
  .bm-chart {
    width: 100%;
    height: 100%;
  }

  .bm-loading {
    display: grid;
    place-items: center;
    height: 100%;
    font-size: 13px;
    color: hsl(var(--foreground) / 50%);
  }
</style>
