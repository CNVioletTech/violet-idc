import { onUnmounted, ref } from 'vue';

/**
 * 「发送验证码」按钮的倒计时。
 * run(fn)：fn 真正去发请求并返回后端给的重发间隔（秒）；发送失败不进入倒计时。
 */
export function useCountdown(fallback = 60) {
  const seconds = ref(0);
  const sending = ref(false);
  let timer: ReturnType<typeof setInterval> | undefined;

  function stop() {
    clearInterval(timer);
    timer = undefined;
    seconds.value = 0;
  }

  async function run(fn: () => Promise<number | undefined>) {
    if (sending.value || seconds.value > 0) return false;
    sending.value = true;
    try {
      const n = await fn();
      stop();
      seconds.value = typeof n === 'number' && n > 0 ? n : fallback;
      timer = setInterval(() => {
        seconds.value -= 1;
        if (seconds.value <= 0) stop();
      }, 1000);
      return true;
    } catch {
      return false;
    } finally {
      sending.value = false;
    }
  }

  onUnmounted(stop);
  return { run, seconds, sending, stop };
}
