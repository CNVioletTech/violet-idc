/**
 * 规格预设：一键给商品套上一组常用规格模板，免得逐条建。
 *
 * 键名与开通插件的规格映射对齐（魔方云/PVE 插件默认读 cpu / memory_gb / system_disk / bw），
 * 改键名要同步改插件配置里的「规格字段名」。
 */
export interface SpecPresetItem {
  name: string;
  code: string;
  input_type: 'input' | 'slider' | 'select';
  unit?: string;
  min_value?: number;
  max_value?: number;
  step?: number;
  default_value?: string;
  required?: boolean;
  /** select 型的选项；price_factor 为价格系数（1 = 基础价） */
  options?: { label: string; value: string; price_factor: string }[];
  /** 可选项：向导里默认「不启用」，配了才在购买页出现（快照/备份/网络类型/盘性能） */
  optional?: boolean;
}

export interface SpecPreset {
  key: string;
  title: string;
  description: string;
  items: SpecPresetItem[];
}

export const SPEC_PRESETS: SpecPreset[] = [
  {
    key: 'vm',
    title: '云主机',
    description: 'CPU / 内存 / 系统盘 / 带宽 / 数据盘 / IP 数，滑块选配，适合 PVE、魔方云等按规格开通的产品',
    items: [
      { name: 'CPU', code: 'cpu', input_type: 'slider', unit: '核', min_value: 1, max_value: 64, step: 1, default_value: '2', required: true },
      { name: '内存', code: 'memory_gb', input_type: 'slider', unit: 'GB', min_value: 1, max_value: 256, step: 1, default_value: '4', required: true },
      { name: '系统盘', code: 'system_disk', input_type: 'slider', unit: 'GB', min_value: 20, max_value: 2000, step: 10, default_value: '40', required: true },
      { name: '带宽', code: 'bw', input_type: 'slider', unit: 'Mbps', min_value: 1, max_value: 1000, step: 1, default_value: '5', required: true },
      { name: '数据盘', code: 'data_disk', input_type: 'slider', unit: 'GB', min_value: 0, max_value: 2000, step: 10, default_value: '0', required: false },
      { name: 'IP 数量', code: 'ip_num', input_type: 'slider', unit: '个', min_value: 1, max_value: 10, step: 1, default_value: '1', required: false },
      // ---- 以下为可选项：值是档位编号（数值，方便按档定价），魔方云插件负责翻译成接口字段 ----
      {
        name: '网络类型',
        code: 'network_type',
        input_type: 'select',
        optional: true,
        default_value: '1',
        options: [
          { label: '经典网络', value: '1', price_factor: '1' },
          { label: 'VPC 专有网络', value: '2', price_factor: '1' }
        ]
      },
      {
        name: '快照数量',
        code: 'snap_num',
        input_type: 'select',
        unit: '个',
        optional: true,
        default_value: '-1',
        // -1 = 无（魔方云语义：不允许），其余为数量上限
        options: [
          { label: '无', value: '-1', price_factor: '1' },
          { label: '1 个', value: '1', price_factor: '1' },
          { label: '2 个', value: '2', price_factor: '1' },
          { label: '3 个', value: '3', price_factor: '1' },
          { label: '5 个', value: '5', price_factor: '1' }
        ]
      },
      {
        name: '备份数量',
        code: 'backup_num',
        input_type: 'select',
        unit: '个',
        optional: true,
        default_value: '-1',
        options: [
          { label: '无', value: '-1', price_factor: '1' },
          { label: '1 个', value: '1', price_factor: '1' },
          { label: '2 个', value: '2', price_factor: '1' },
          { label: '3 个', value: '3', price_factor: '1' },
          { label: '5 个', value: '5', price_factor: '1' }
        ]
      },
      {
        name: '系统盘性能',
        code: 'system_disk_perf',
        input_type: 'select',
        optional: true,
        default_value: '1',
        // 1 普通硬盘（不限速）/ 2 SSD（200MB/s、3000 IOPS）/ 3 高性能 NVMe（500MB/s、10000 IOPS），限速值在魔方云插件里
        options: [
          { label: '普通硬盘', value: '1', price_factor: '1' },
          { label: 'SSD', value: '2', price_factor: '1' },
          { label: '高性能 NVMe', value: '3', price_factor: '1' }
        ]
      },
      {
        name: '数据盘性能',
        code: 'data_disk_perf',
        input_type: 'select',
        optional: true,
        default_value: '1',
        options: [
          { label: '普通硬盘', value: '1', price_factor: '1' },
          { label: 'SSD', value: '2', price_factor: '1' },
          { label: '高性能 NVMe', value: '3', price_factor: '1' }
        ]
      }
    ]
  },
  {
    key: 'server',
    title: '独立服务器',
    description: '固定几档配置供客户选择（CPU 型号 / 内存 / 硬盘 / 带宽），按档位系数计价',
    items: [
      {
        name: 'CPU',
        code: 'cpu_model',
        input_type: 'select',
        required: true,
        options: [
          { label: 'E5-2680v4 ×2', value: 'e5-2680v4x2', price_factor: '1' },
          { label: 'Gold 6133 ×2', value: 'gold-6133x2', price_factor: '1.6' },
          { label: 'EPYC 7K62 ×2', value: 'epyc-7k62x2', price_factor: '2.2' }
        ]
      },
      {
        name: '内存',
        code: 'memory_gb',
        input_type: 'select',
        unit: 'GB',
        required: true,
        options: [
          { label: '64 GB', value: '64', price_factor: '1' },
          { label: '128 GB', value: '128', price_factor: '1.3' },
          { label: '256 GB', value: '256', price_factor: '1.8' }
        ]
      },
      {
        name: '硬盘',
        code: 'disk',
        input_type: 'select',
        required: true,
        options: [
          { label: '1 TB NVMe', value: '1tb-nvme', price_factor: '1' },
          { label: '2 TB NVMe', value: '2tb-nvme', price_factor: '1.2' },
          { label: '2×2 TB NVMe', value: '2x2tb-nvme', price_factor: '1.5' }
        ]
      },
      { name: '带宽', code: 'bw', input_type: 'slider', unit: 'Mbps', min_value: 10, max_value: 1000, step: 10, default_value: '50', required: true }
    ]
  },
  {
    key: 'none',
    title: '无规格',
    description: '软件授权、SSL 证书、增值服务等固定价商品，不需要规格',
    items: []
  }
];
