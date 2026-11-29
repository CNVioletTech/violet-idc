/** 树形数据的几个小工具 */

interface ToTreeOptions<T> {
  /** 子节点放在哪个字段，默认 children */
  childrenField?: string;
  data?: null | T[];
  /** 节点自己的 id 字段 */
  idField?: string;
  /** 指向上级的字段 */
  parentIdField?: string;
  /** 顶级节点的上级 id；不传时自动找出「上级不在列表里」的节点作为顶级 */
  parentId?: unknown;
}

/** 把带上级 id 的平铺列表转成树 */
export function toTree<T extends Record<string, any>>(
  option: ToTreeOptions<T>,
): T[] {
  const {
    childrenField = 'children',
    data,
    idField = 'id',
    parentIdField = 'parentId',
  } = option;
  if (!data?.length) return [];
  const nodes = data.map((d) => ({ ...d })) as Array<Record<string, any>>;
  const byId = new Map<unknown, Record<string, any>>();
  for (const n of nodes) byId.set(n[idField], n);
  const roots: Array<Record<string, any>> = [];
  for (const n of nodes) {
    const pid = n[parentIdField];
    const isRoot =
      'parentId' in option ? pid === option.parentId : !byId.has(pid);
    const parent = isRoot ? undefined : byId.get(pid);
    if (parent && parent !== n) (parent[childrenField] ??= []).push(n);
    else roots.push(n);
  }
  return roots as T[];
}

/** 遍历树，回调返回 false 时不再往这个节点的下级走 */
export function eachTree<T extends Record<string, any>>(
  data: null | T[] | undefined,
  callback: (item: T, index: number, parent?: T) => unknown,
  childrenField = 'children',
  parent?: T,
) {
  data?.forEach((d, i) => {
    if (callback(d, i, parent) !== false)
      eachTree(d[childrenField], callback, childrenField, d);
  });
}

/** 把树的每个节点换成回调返回的新节点；返回空值的节点丢掉 */
export function mapTree<
  T extends Record<string, any>,
  R extends Record<string, any> = T,
>(
  data: null | T[] | undefined,
  formatter: (item: T, index: number, parent?: R) => null | R | undefined,
  childrenField = 'children',
  resultChildrenField = 'children',
  parent?: R,
): R[] {
  const out: R[] = [];
  data?.forEach((d, i) => {
    const item = formatter(d, i, parent);
    if (!item) return;
    const children = d[childrenField];
    if (children?.length) {
      (item as any)[resultChildrenField] = mapTree(
        children,
        formatter,
        childrenField,
        resultChildrenField,
        item,
      );
    }
    out.push(item);
  });
  return out;
}

/** 在树里找第一个满足条件的节点 */
export function findTree<T extends Record<string, any>>(
  data: null | T[] | undefined,
  predicate: (item: T, index: number) => boolean,
  childrenField = 'children',
): T | undefined {
  if (!data) return undefined;
  for (const [i, d] of data.entries()) {
    if (predicate(d, i)) return d;
    const found = findTree(d[childrenField], predicate, childrenField);
    if (found) return found;
  }
  return undefined;
}

/** 在组件的插槽内容里找出指定名字的子组件节点 */
export function queryChild(nodes: any[] | undefined, name: string): any {
  for (const n of nodes ?? []) {
    if (n?.type?.name === name) return n;
    const inner = Array.isArray(n?.children)
      ? queryChild(n.children, name)
      : undefined;
    if (inner) return inner;
  }
  return undefined;
}
