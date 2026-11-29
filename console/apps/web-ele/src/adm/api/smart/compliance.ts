/**
 * smart 计费后端 — 合规域与实例自助运维接口
 * （电子合同 / 备案申请 / VM 电源与远端状态）
 */
import request from '@/utils/request';
import type { ApiResult } from '@/api';
import { pageList, getDetail } from '@/api/smart/finance';
import { userVmOps } from '@/api/smart/vm-ops';

async function doPost(url: string, body?: Record<string, unknown>) {
  const res = await request.post<ApiResult<unknown>>(url, body ?? {});
  if (res.data.code === 0) {
    return res.data.data;
  }
  return Promise.reject(new Error(res.data.message));
}

// ============ 电子合同 ============
export const CONTRACT_STATUS: Record<number, { text: string; type: string }> = {
  0: { text: '待签署', type: 'warning' },
  1: { text: '已签署', type: 'success' }
};

export const listMyContracts = (params: Record<string, unknown>) =>
  pageList('/v1/contracts', params);
export const getMyContract = (id: number) => getDetail(`/v1/contracts/${id}`);
export const signContract = (id: number) => doPost(`/v1/contracts/${id}/sign`);
export const listAdminContracts = (params: Record<string, unknown>) =>
  pageList('/v1/admin/contracts', params);

// ============ 备案申请 ============
export const FILING_STATUS: Record<number, { text: string; type: string }> = {
  0: { text: '草稿', type: 'info' },
  1: { text: '已提交', type: 'primary' },
  2: { text: '审核中', type: 'warning' },
  3: { text: '已备案', type: 'success' },
  4: { text: '已驳回', type: 'danger' }
};

export interface FilingBody {
  domain: string;
  org_type: number;
  org_name: string;
  contact_name?: string;
  contact_phone?: string;
}

export const listMyFilings = (params: Record<string, unknown>) =>
  pageList('/v1/icp-filings', params);
export const createFiling = (body: FilingBody) =>
  doPost('/v1/icp-filings', { ...body });
export async function updateFiling(id: number, body: FilingBody) {
  const res = await request.put<ApiResult<unknown>>(
    `/v1/icp-filings/${id}`,
    body
  );
  if (res.data.code === 0) {
    return res.data.data;
  }
  return Promise.reject(new Error(res.data.message));
}
export const submitFiling = (id: number) =>
  doPost(`/v1/icp-filings/${id}/submit`);

export const listAdminFilings = (params: Record<string, unknown>) =>
  pageList('/v1/admin/icp-filings', params);
export const reviewFiling = (
  id: number,
  status: number,
  filingNo?: string,
  remark?: string
) =>
  doPost(`/v1/admin/icp-filings/${id}/review`, {
    status,
    filing_no: filingNo || '',
    remark: remark || ''
  });

// ============ 实例自助运维 ============
// 实现已迁到 vm-ops.ts（用户端/管理端共用一套工厂，只差前缀）；
// 这里保留原导出名与签名，委托给用户端前缀实例，调用方零改动。
export type {
  PowerAction,
  VMSnapshot,
  VMBackup,
  VMFirewallRule,
  VMCapabilities,
  VMMetricPoint,
  VMTimeframe,
  VMOSImage,
  VMISOImage,
  VMIPAddress,
  SSLStatus,
  SSLOrder,
  SSLCertificate
} from '@/api/smart/vm-ops';
export { SSL_STATUS } from '@/api/smart/vm-ops';

export const powerInstance = userVmOps.powerInstance;
/** 重置操作系统密码；新密码只在本次响应里给一次 */
export const resetInstancePassword = userVmOps.resetInstancePassword;
/** 救援系统：enter 返回救援环境临时密码（只给一次），exit 无返回 */
export const rescueInstance = userVmOps.rescueInstance;
export const getRemoteStatus = userVmOps.getRemoteStatus;

// ---- 快照 ----
export const listSnapshots = userVmOps.listSnapshots;
export const createSnapshot = userVmOps.createSnapshot;
export const deleteSnapshot = userVmOps.deleteSnapshot;
export const rollbackSnapshot = userVmOps.rollbackSnapshot;

// ---- 备份 ----
export const listBackups = userVmOps.listBackups;
export const createBackup = userVmOps.createBackup;
export const restoreBackup = userVmOps.restoreBackup;
export const deleteBackup = userVmOps.deleteBackup;

// ---- 防火墙 ----
export const listFirewallRules = userVmOps.listFirewallRules;
export const addFirewallRule = userVmOps.addFirewallRule;
export const deleteFirewallRule = userVmOps.deleteFirewallRule;

// ---- 控制台 ----
export const getConsoleURL = userVmOps.getConsoleURL;

// ---- 能力探测 ----
export const getVMCapabilities = userVmOps.getVMCapabilities;

// ---- 监控曲线 ----
export const getMetricsHistory = userVmOps.getMetricsHistory;

// ---- 重装系统 ----
export const listOSImages = userVmOps.listOSImages;
/**
 * 重装系统：**系统盘连同数据一起清空**。
 * 返回的 access 里带新的初始密码，只给这一次，务必展示给用户。
 */
export const reinstallInstance = userVmOps.reinstallInstance;

// ---- ISO 光驱 ----
export const listISOs = userVmOps.listISOs;
export const attachISO = userVmOps.attachISO;
export const detachISO = userVmOps.detachISO;

// ---- 附加 IP / rDNS ----
export const listInstanceIPs = userVmOps.listInstanceIPs;
export const attachInstanceIP = userVmOps.attachInstanceIP;
export const detachInstanceIP = userVmOps.detachInstanceIP;
export const setInstanceRDNS = userVmOps.setInstanceRDNS;

// ---- SSL 证书自助 ----
export const getSSLOrder = userVmOps.getSSLOrder;
export const getSSLChallenge = userVmOps.getSSLChallenge;
export const verifySSL = userVmOps.verifySSL;
export const getSSLCertificate = userVmOps.getSSLCertificate;
/** 下载证书 zip；后端出错时 body 是 JSON 信封而不是 zip，会解出来抛错 */
export const downloadSSLZip = userVmOps.downloadSSLZip;
