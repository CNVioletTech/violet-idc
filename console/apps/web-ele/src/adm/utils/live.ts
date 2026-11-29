/**
 * 页面实时刷新：订阅后端的「数据变了」信号（pkg/live），收到就重新拉数据。
 *
 * 用法（页面里）：
 *   useLive(['orders'], () => reload());
 *
 * - 单例 WebSocket：管理端连 /v1/admin/ws，租户端连 /v1/ws，凭证在 Cookie 里，
 *   同源握手自动带上，不用传 token。断线按 2s→30s 退避重连。
 * - 同一模块 500ms 内多条信号合并成一次刷新：批量操作时后端会连发很多条。
 * - 兜底轮询：WebSocket 没连上（代理不支持、被防火墙拦）时每 60s 刷一次；
 *   连上了就不轮询。页面不可见（切到别的标签页）时两者都暂停，回来先刷一次。
 * - 组件卸载自动退订；keep-alive 页签失活时也暂停（onDeactivated）。
 */
import {
  onActivated,
  onBeforeUnmount,
  onDeactivated,
  onMounted,
  ref
} from 'vue';
import { getLoginMode } from '@/utils/login-mode';

export type LiveModule =
  | 'orders'
  | 'tickets'
  | 'instances'
  | 'balance'
  | 'notifications';

export interface LiveEvent {
  module: LiveModule | string;
  tenant_id?: number;
  id?: number;
  at: number;
}

type Listener = (ev: LiveEvent) => void;

/** 当前连接状态，供页面显示"实时"小圆点之类的用途 */
export const liveConnected = ref(false);

const listeners = new Set<Listener>();
let socket: WebSocket | null = null;
let reconnectDelay = 2000;
let reconnectTimer: number | undefined;
let wanted = false; // 有订阅者时才保持连接

function wsUrl(): string {
  const base = (import.meta.env.VITE_API_URL || '/api').replace(/\/$/, '');
  const path = getLoginMode() === 'user' ? '/v1/ws' : '/v1/admin/ws';
  const abs = base.startsWith('http')
    ? base
    : `${location.protocol}//${location.host}${base}`;
  return abs.replace(/^http/, 'ws') + path;
}

function connect() {
  if (!wanted || socket) return;
  if (reconnectTimer) {
    window.clearTimeout(reconnectTimer);
    reconnectTimer = void 0;
  }
  let ws: WebSocket;
  try {
    ws = new WebSocket(wsUrl());
  } catch {
    scheduleReconnect();
    return;
  }
  socket = ws;
  ws.onopen = () => {
    reconnectDelay = 2000;
    liveConnected.value = true;
  };
  ws.onmessage = (e) => {
    let msg: any;
    try {
      msg = JSON.parse(e.data);
    } catch {
      return;
    }
    if (msg?.event !== 'live' || !msg.data) return;
    const ev = msg.data as LiveEvent;
    listeners.forEach((fn) => {
      try {
        fn(ev);
      } catch {
        /* 单个页面的处理错误不影响其它页面 */
      }
    });
  };
  ws.onclose = () => {
    socket = null;
    liveConnected.value = false;
    scheduleReconnect();
  };
  ws.onerror = () => ws.close();
}

function scheduleReconnect() {
  if (!wanted || reconnectTimer) return;
  reconnectTimer = window.setTimeout(() => {
    reconnectTimer = void 0;
    connect();
  }, reconnectDelay);
  reconnectDelay = Math.min(reconnectDelay * 2, 30000);
}

function disconnect() {
  wanted = false;
  if (reconnectTimer) {
    window.clearTimeout(reconnectTimer);
    reconnectTimer = void 0;
  }
  socket?.close();
  socket = null;
  liveConnected.value = false;
}

function subscribe(fn: Listener) {
  listeners.add(fn);
  wanted = true;
  connect();
  return () => {
    listeners.delete(fn);
    if (listeners.size === 0) disconnect();
  };
}

/** 登出时调用，断开连接（下次订阅会以新身份重连） */
export function liveReset() {
  listeners.clear();
  disconnect();
}

export interface UseLiveOptions {
  /** 合并窗口（毫秒），默认 500 */
  debounce?: number;
  /** WebSocket 不可用时的轮询间隔（毫秒），默认 60000；0 = 不轮询 */
  fallbackMs?: number;
  /** 只关心某个 id（详情页）；不传则任何 id 都触发 */
  id?: () => number | string | undefined;
}

/**
 * 在页面里订阅若干模块，数据变化时执行 refresh。
 * refresh 里放页面自己的重新拉取逻辑，注意用"保持当前页码"的 reload。
 */
export function useLive(
  modules: Array<LiveModule | string>,
  refresh: () => void | Promise<unknown>,
  opts: UseLiveOptions = {}
) {
  const debounce = opts.debounce ?? 500;
  const fallbackMs = opts.fallbackMs ?? 60000;
  const wanted = new Set(modules);
  let active = false;
  let debounceTimer: number | undefined;
  let pollTimer: number | undefined;
  let unsubscribe: (() => void) | undefined;
  let pending = false;

  const fire = () => {
    if (!active || document.visibilityState === 'hidden') {
      pending = true;
      return;
    }
    pending = false;
    void refresh();
  };
  const schedule = () => {
    if (debounceTimer) window.clearTimeout(debounceTimer);
    debounceTimer = window.setTimeout(fire, debounce);
  };
  const onEvent = (ev: LiveEvent) => {
    if (!wanted.has(ev.module)) return;
    if (opts.id && ev.id) {
      const want = opts.id();
      if (want !== undefined && String(want) !== String(ev.id)) return;
    }
    schedule();
  };
  const startPoll = () => {
    if (!fallbackMs || pollTimer) return;
    pollTimer = window.setInterval(() => {
      // 连着 WebSocket 时不轮询，省流量也省后端
      if (!liveConnected.value) fire();
    }, fallbackMs);
  };
  const stopPoll = () => {
    if (pollTimer) window.clearInterval(pollTimer);
    pollTimer = void 0;
  };
  const onVisible = () => {
    if (document.visibilityState === 'visible' && pending) fire();
  };

  const start = () => {
    if (active) return;
    active = true;
    unsubscribe = subscribe(onEvent);
    startPoll();
    document.addEventListener('visibilitychange', onVisible);
    if (pending) fire();
  };
  const stop = () => {
    active = false;
    unsubscribe?.();
    unsubscribe = void 0;
    stopPoll();
    if (debounceTimer) window.clearTimeout(debounceTimer);
    document.removeEventListener('visibilitychange', onVisible);
  };

  onMounted(start);
  onActivated(start);
  onDeactivated(stop);
  onBeforeUnmount(stop);
  return { stop, start };
}
