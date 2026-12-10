/**
 * 「只认最后一次」：同一个地方先后发了几次请求（关掉一张单据马上点开另一张、快速切换可用区或接入点），
 * 先发的可能后回来，把后选的那个的内容盖掉。每次发请求前 begin() 拿一个「我还是不是最后一次」的函数，
 * 回包以后先问它，不是就丢掉这次的结果（连 loading、报错提示都不动，那些归最后一次管）。
 */
export interface LatestOnly {
  /** 开始新的一次：之前在途的都作废。返回的函数回答「这一次还是不是最后一次」 */
  begin: () => () => boolean;
  /** 不发新请求，只把在途的作废（关掉弹窗、清空选择时调） */
  cancel: () => void;
}

export function latestOnly(): LatestOnly {
  let seq = 0;
  return {
    begin() {
      const mine = ++seq;
      return () => mine === seq;
    },
    cancel() {
      seq++;
    },
  };
}

/** 按键分开记的「只认最后一次」：一组各自独立的请求（每个下拉框的候选各拉各的） */
export interface LatestByKey {
  begin: (key: string) => () => boolean;
  /** 全部作废（整组换了，比如换了接入点） */
  cancelAll: () => void;
  /**
   * 整组还是不是原来那一组（之后没有 cancelAll 过）。一个接一个发的一串请求（依次拉几个下拉框的候选）
   * 每发下一个之前先问：整组换了就不往下发——不然会拿旧的那一组的键去问新的那一组。
   */
  group: () => () => boolean;
}

export function latestByKey(): LatestByKey {
  // 换代：cancelAll 之后，之前任何一个键发出去的请求都不作数
  let generation = 0;
  const seqs = new Map<string, number>();
  return {
    begin(key) {
      const mine = (seqs.get(key) ?? 0) + 1;
      seqs.set(key, mine);
      const born = generation;
      return () => born === generation && seqs.get(key) === mine;
    },
    cancelAll() {
      generation++;
      seqs.clear();
    },
    group() {
      const born = generation;
      return () => born === generation;
    },
  };
}
