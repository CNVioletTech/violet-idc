import { ref, onUnmounted } from 'vue';

/**
 * 「发送验证码」按钮的倒计时。
 * send(fn) 里 fn 负责真正发请求并返回后端给的重发间隔（秒）；失败不进入倒计时。
 */
export function useSendCode(defaultInterval = 60) {
  const seconds = ref(0);
  const sending = ref(false);
  let timer: ReturnType<typeof setInterval> | null = null;

  const stop = () => {
    if (timer) {
      clearInterval(timer);
      timer = null;
    }
    seconds.value = 0;
  };

  const start = (n: number) => {
    stop();
    seconds.value = n > 0 ? n : defaultInterval;
    timer = setInterval(() => {
      seconds.value -= 1;
      if (seconds.value <= 0) stop();
    }, 1000);
  };

  const send = async (fn: () => Promise<number | void>) => {
    if (sending.value || seconds.value > 0) return false;
    sending.value = true;
    try {
      const n = await fn();
      start(typeof n === 'number' ? n : defaultInterval);
      return true;
    } finally {
      sending.value = false;
    }
  };

  onUnmounted(stop);
  return { seconds, sending, send, stop };
}
