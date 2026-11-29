/**
 * 中文域名的显示：把 punycode（xn--…）那几段还原成中文。
 *
 * 域名列表、订单行的接口给了 unicode_name，直接用；上游任务这类只给 name（punycode）的地方用这里还原。
 * 按 RFC 3492 解码，不引第三方包。解不开的段原样显示，不抛错。
 */
const BASE = 36;
const TMIN = 1;
const TMAX = 26;
const SKEW = 38;
const DAMP = 700;

function adapt(delta: number, points: number, first: boolean) {
  let d = first ? Math.floor(delta / DAMP) : Math.floor(delta / 2);
  d += Math.floor(d / points);
  let k = 0;
  while (d > ((BASE - TMIN) * TMAX) / 2) {
    d = Math.floor(d / (BASE - TMIN));
    k += BASE;
  }
  return k + Math.floor(((BASE - TMIN + 1) * d) / (d + SKEW));
}

function digitOf(code: number) {
  if (code >= 48 && code <= 57) return code - 22; // 0-9 → 26-35
  if (code >= 65 && code <= 90) return code - 65; // A-Z
  if (code >= 97 && code <= 122) return code - 97; // a-z
  return BASE;
}

/** 解一段（不带 xn-- 前缀）；格式不对时返回 null */
function decodeLabel(input: string): null | string {
  const out: number[] = [];
  const dash = input.lastIndexOf('-');
  for (let j = 0; j < Math.max(dash, 0); j++) {
    const c = input.codePointAt(j)!;
    if (c >= 0x80) return null;
    out.push(c);
  }
  let i = 0;
  let n = 128;
  let bias = 72;
  for (let pos = dash > 0 ? dash + 1 : 0; pos < input.length; ) {
    const old = i;
    let w = 1;
    for (let k = BASE; ; k += BASE) {
      if (pos >= input.length) return null;
      const digit = digitOf(input.codePointAt(pos++)!);
      if (digit >= BASE) return null;
      i += digit * w;
      const t = k <= bias ? TMIN : k >= bias + TMAX ? TMAX : k - bias;
      if (digit < t) break;
      w *= BASE - t;
    }
    const len = out.length + 1;
    bias = adapt(i - old, len, old === 0);
    n += Math.floor(i / len);
    i %= len;
    if (n > 1_114_111) return null; // 超过 Unicode 的最大码位（U+10FFFF）
    out.splice(i++, 0, n);
  }
  return String.fromCodePoint(...out);
}

/** xn--fiq228c.example.com → 中文.example.com；本来就是 ASCII 的原样返回 */
export function domainText(name?: null | string): string {
  if (!name) return '';
  return name
    .split('.')
    .map((label) =>
      label.toLowerCase().startsWith('xn--')
        ? (decodeLabel(label.slice(4)) ?? label)
        : label,
    )
    .join('.');
}
