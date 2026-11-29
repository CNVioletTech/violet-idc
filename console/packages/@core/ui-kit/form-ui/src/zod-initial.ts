import type { ZodTypeAny } from 'zod';

import {
  ZodArray,
  ZodBoolean,
  ZodDefault,
  ZodEffects,
  ZodIntersection,
  ZodNullable,
  ZodNumber,
  ZodObject,
  ZodOptional,
  ZodRecord,
  ZodString,
  ZodTuple,
  ZodUnion,
} from 'zod';

const isPlainObject = (v: unknown): v is Record<string, unknown> =>
  typeof v === 'object' && v !== null && !Array.isArray(v);

/**
 * 按 zod 规则的结构给表单字段取初始值。
 *
 * - 写了 .default(x) 的取 x；
 * - 对象逐个字段往下取；
 * - refine / transform、optional、nullable 这类包了一层的，看里面那层；
 * - 交集两边都是对象就合起来，联合取第一种；
 * - 其余给这个类型的空值：字符串 ''、数字 0、布尔 false、数组 []、键值表 {}；
 * - 认不出的类型返回 undefined（表单里就是没填）。
 */
export function zodInitialValue(schema: ZodTypeAny): unknown {
  if (schema instanceof ZodDefault) return schema._def.defaultValue();
  if (schema instanceof ZodObject) {
    const out: Record<string, unknown> = {};
    for (const [key, field] of Object.entries(
      schema.shape as Record<string, ZodTypeAny>,
    )) {
      out[key] = zodInitialValue(field);
    }
    return out;
  }
  if (schema instanceof ZodEffects) return zodInitialValue(schema.innerType());
  if (schema instanceof ZodOptional || schema instanceof ZodNullable) {
    return zodInitialValue(schema.unwrap());
  }
  if (schema instanceof ZodIntersection) {
    const left = zodInitialValue(schema._def.left);
    const right = zodInitialValue(schema._def.right);
    return isPlainObject(left) && isPlainObject(right)
      ? { ...left, ...right }
      : (left ?? right);
  }
  if (schema instanceof ZodUnion) {
    const [first] = schema.options as ZodTypeAny[];
    return first ? zodInitialValue(first) : undefined;
  }
  if (schema instanceof ZodString) return '';
  if (schema instanceof ZodNumber) return 0;
  if (schema instanceof ZodBoolean) return false;
  if (schema instanceof ZodArray || schema instanceof ZodTuple) return [];
  if (schema instanceof ZodRecord) return {};
  return undefined;
}
