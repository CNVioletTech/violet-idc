<!-- 渠道专属信息：把上游返回的原始对象翻译成人能读的字段表 -->
<template>
  <div class="channel-info">
    <el-descriptions
      v-if="rows.length"
      :column="column"
      size="small"
      border
      class="channel-info__table"
    >
      <el-descriptions-item
        v-for="row in rows"
        :key="row.path"
        :label="row.label"
      >
        <el-tooltip
          v-if="row.full && row.full !== row.value"
          :content="row.full"
          placement="top"
        >
          <span class="channel-info__val">{{ row.value }}</span>
        </el-tooltip>
        <span v-else class="channel-info__val">{{ row.value }}</span>
      </el-descriptions-item>
    </el-descriptions>
    <span v-else-if="!hasRaw">-</span>

    <div v-if="hasRaw" class="channel-info__raw">
      <el-link type="info" :underline="false" @click="showRaw = !showRaw">
        {{ showRaw ? $t('收起原始数据') : $t('查看原始数据') }}
      </el-link>
      <pre v-if="showRaw" class="channel-info__pre">{{ rawText }}</pre>
    </div>
  </div>
</template>

<script setup lang="ts">
  import { curSymbol, loadCurrencies } from '@/utils/currency';
  loadCurrencies();
  import { computed, ref } from 'vue';

  const props = withDefaults(
    defineProps<{
      raw?: Record<string, any> | null;
      /** 渠道标识：zjmf / mofang / proxmox…，用来挑字段字典 */
      provisioner?: string;
      column?: number;
    }>(),
    { raw: null, provisioner: '', column: 3 }
  );

  const showRaw = ref(false);

  /**
   * 字段字典：上游对象里的路径 → 中文标签与格式化。
   * 魔方财务 v10 供货接口（zjmf）与魔方云（mofang）的主机对象长得很像，共用一份。
   * 没列出来的路径按"路径转标签"兜底显示；对象/数组只在原始数据里看。
   */
  type Fmt = (v: any) => string;
  const ts: Fmt = (v) => {
    const n = Number(v);
    if (!n) return '-';
    return new Date(n > 1e11 ? n : n * 1000).toLocaleString('zh-CN', {
      hour12: false
    });
  };
  const money: Fmt = (v) => `${curSymbol.value}${v}`;
  const mb: Fmt = (v) => {
    const n = Number(v);
    if (!n) return '-';
    return n >= 1024 ? `${(n / 1024).toFixed(n % 1024 ? 1 : 0)} GB` : `${n} MB`;
  };
  const gb: Fmt = (v) => (Number(v) ? `${v} GB` : '-');
  const mbps: Fmt = (v) => (Number(v) ? `${v} Mbps` : '-');
  const yesNo: Fmt = (v) => (Number(v) || v === true ? '是' : '否');
  const secretFmt: Fmt = (v) => (v ? '已保存（打码）' : '-');
  const statusFmt: Fmt = (v) =>
    (
      ({
        Active: '运行中',
        Pending: '开通中',
        Suspended: '已暂停',
        Terminated: '已终止',
        Cancelled: '已取消',
        on: '开机',
        off: '关机'
      }) as Record<string, string>
    )[String(v)] ?? String(v);

  const DICT: Record<string, { label: string; fmt?: Fmt }> = {
    // 上游主机（魔方财务 host 对象）
    'host.id': { label: '上游主机 ID' },
    'host.name': { label: '上游主机名' },
    'host.status': { label: '上游状态', fmt: statusFmt },
    'host.product_name': { label: '上游商品' },
    'host.product_id': { label: '上游商品 ID' },
    'host.order_id': { label: '上游订单号' },
    'host.base_info': { label: '配置' },
    'host.base_price': { label: '上游单价', fmt: money },
    'host.first_payment_amount': { label: '上游首付', fmt: money },
    'host.renew_amount': { label: '上游续费价', fmt: money },
    'host.billing_cycle_name': { label: '上游周期' },
    'host.active_time': { label: '上游开通时间', fmt: ts },
    'host.due_time': { label: '上游到期时间', fmt: ts },
    'host.next_payment_time': { label: '上游下次扣费', fmt: ts },
    'host.auto_renew': { label: '上游自动续费', fmt: yesNo },
    'host.renew_forbidden': { label: '禁止续费', fmt: yesNo },
    'host.suspend_reason': { label: '暂停原因' },
    'host.notes': { label: '上游备注' },
    'host.upstream_host_id': { label: '上上游主机 ID' },
    'host.addition.area': { label: '地区' },
    'host.addition.city': { label: '城市' },
    'host.addition.image_name': { label: '镜像' },
    'host.addition.username': { label: '登录用户' },
    'host.addition.password': { label: '登录密码', fmt: secretFmt },
    'host.addition.port': { label: 'SSH/远程端口' },
    // IP
    'ip.dedicate_ip': { label: '独立 IP' },
    'ip.assign_ip': { label: '分配 IP' },
    'ip.ip_num': { label: 'IP 数量' },
    // 规格
    cpu: { label: 'CPU 核数' },
    memory_mb: { label: '内存', fmt: mb },
    'specs.cpu': { label: 'CPU 核数' },
    'specs.bw': { label: '带宽', fmt: mbps },
    'specs.image': { label: '镜像' },
    'specs.line': { label: '线路' },
    'specs.memory': { label: '内存', fmt: gb },
    'specs.disk': { label: '系统盘', fmt: gb },
    'specs.data_disk': { label: '数据盘' },
    // 魔方云实例
    'mf_cloud.ip': { label: '公网 IP' },
    'mf_cloud.bw': { label: '带宽', fmt: mbps },
    'mf_cloud.cpu': { label: 'CPU 核数' },
    'mf_cloud.memory': { label: '内存', fmt: gb },
    'mf_cloud.gpu': { label: 'GPU' },
    'mf_cloud.ip_num': { label: '额外 IPv4 数' },
    'mf_cloud.ipv6_num': { label: 'IPv6 数' },
    'mf_cloud.image.name': { label: '镜像' },
    'mf_cloud.line.name': { label: '线路' },
    'mf_cloud.line.bill_type': { label: '计费类型' },
    'mf_cloud.data_center.area': { label: '数据中心' },
    'mf_cloud.data_center.city': { label: '机房城市' },
    'mf_cloud.data_disk.count': { label: '数据盘数量' },
    'mf_cloud.data_disk.total_size': { label: '数据盘容量', fmt: gb },
    'mf_cloud.backup_num': { label: '备份份数' },
    'mf_cloud.backup_mode': { label: '备份模式' },
    'mf_cloud.system_disk': { label: '系统盘', fmt: gb },
    'mf_cloud.os': { label: '操作系统' },
    'mf_cloud.status': { label: '云主机状态', fmt: statusFmt },
    'mf_cloud.password': { label: '面板密码', fmt: secretFmt },
    // Proxmox / 通用
    vmid: { label: 'VMID' },
    node: { label: '节点' },
    status: { label: '状态', fmt: statusFmt },
    uptime: { label: '运行时长' }
  };

  /** 这些子树只是面板开关/内部参数，不进表格，只在原始数据里看 */
  const SKIP_PREFIX = [
    'mf_cloud.config',
    'mf_cloud.custom_show',
    'host.other_params',
    'host.product_on_demand',
    'mf_cloud.nat_',
    'host.on_demand_',
    'host.change_billing_cycle_id',
    'host.keep_time_price',
    'host.ratio_renew',
    'host.upgrade_renew_cal',
    'host.mode',
    'host.agent',
    'host.pay_type',
    'host.billing_cycle',
    'host.billing_cycle_time',
    'host.auto_release_time',
    'host.suspend_type',
    'host.addition.image_icon',
    'host.addition.country_id',
    'mf_cloud.image.',
    'mf_cloud.line.',
    'mf_cloud.data_center.',
    'mf_cloud.backup_cart_url'
  ];
  const SKIP_EXACT = new Set([
    'mf_cloud.image.name',
    'mf_cloud.line.name',
    'mf_cloud.line.bill_type',
    'mf_cloud.data_center.area',
    'mf_cloud.data_center.city'
  ]);

  const SECRET = /password|passwd|secret|token|api_key|apikey|private/i;

  interface Row {
    path: string;
    label: string;
    value: string;
    full?: string;
  }

  const flatten = (obj: any, prefix = '', out: Array<[string, any]> = []) => {
    if (!obj || typeof obj !== 'object' || Array.isArray(obj)) return out;
    for (const [k, v] of Object.entries(obj)) {
      const path = prefix ? `${prefix}.${k}` : k;
      if (v && typeof v === 'object' && !Array.isArray(v))
        flatten(v, path, out);
      else out.push([path, v]);
    }
    return out;
  };

  const humanize = (path: string) =>
    path
      .split('.')
      .pop()!
      .replace(/_/g, ' ')
      .replace(/\b\w/g, (c) => c.toUpperCase());

  const rows = computed<Row[]>(() => {
    const flat = flatten(props.raw);
    const known: Row[] = [];
    const other: Row[] = [];
    for (const [path, v] of flat) {
      if (v === '' || v === null || v === undefined) continue;
      if (Array.isArray(v) && v.length === 0) continue;
      if (!SKIP_EXACT.has(path) && SKIP_PREFIX.some((p) => path.startsWith(p)))
        continue;
      const d = DICT[path];
      let text: string;
      if (SECRET.test(path)) text = secretFmt(v);
      else if (d?.fmt) text = d.fmt(v);
      else if (Array.isArray(v)) text = v.map(String).join(', ');
      else text = String(v);
      const row: Row = {
        path,
        label: d?.label ?? humanize(path),
        value: text.length > 48 ? text.slice(0, 48) + '…' : text,
        full: text
      };
      (d ? known : other).push(row);
    }
    // 字典里有的按字典顺序排在前面，其余按路径
    const order = Object.keys(DICT);
    known.sort((a, b) => order.indexOf(a.path) - order.indexOf(b.path));
    other.sort((a, b) => a.path.localeCompare(b.path));
    return [...known, ...other].slice(0, 40);
  });

  const hasRaw = computed(
    () => !!props.raw && Object.keys(props.raw).length > 0
  );
  const rawText = computed(() => {
    // 原始数据里也不展示密码类字段
    const mask = (o: any): any => {
      if (Array.isArray(o)) return o.map(mask);
      if (o && typeof o === 'object') {
        const r: Record<string, any> = {};
        for (const [k, v] of Object.entries(o))
          r[k] = SECRET.test(k) ? '******' : mask(v);
        return r;
      }
      return o;
    };
    return JSON.stringify(mask(props.raw), null, 2);
  });
</script>

<style scoped>
  .channel-info {
    width: 100%;
    min-width: 0;
  }
  .channel-info__table :deep(.el-descriptions__label) {
    white-space: nowrap;
    width: 110px;
  }
  .channel-info__val {
    word-break: break-all;
  }
  .channel-info__raw {
    margin-top: 6px;
  }
  .channel-info__pre {
    margin: 6px 0 0;
    padding: 8px 10px;
    max-height: 320px;
    overflow: auto;
    font-size: 12px;
    line-height: 1.5;
    background: var(--el-fill-color-light);
    border-radius: 4px;
  }
</style>
