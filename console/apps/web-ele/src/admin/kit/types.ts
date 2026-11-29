/**
 * 管理后台页面用到的类型。名字沿用旧页面里的叫法，搬页面时不用逐个改。
 */
import type { CSSProperties, VNodeChild } from 'vue';

/** 表格的一列 */
export interface Column {
  align?: 'center' | 'left' | 'right';
  className?: string;
  /** 列的唯一标识，没有 prop 的列（操作列等）用它 */
  columnKey?: string;
  fixed?: 'left' | 'right' | boolean;
  formatter?: (
    row: any,
    column: any,
    cellValue: any,
    index: number,
  ) => VNodeChild;
  /** 表头用哪个插槽 */
  headerSlot?: string;
  label?: string;
  minWidth?: number | string;
  prop?: string;
  showOverflowTooltip?: boolean;
  /** 单元格用哪个插槽 */
  slot?: string;
  sortable?: 'custom' | boolean;
  /** index 序号列 / selection 勾选列 / expand 展开列 */
  type?: 'expand' | 'index' | 'selection';
  width?: number | string;
  [key: string]: unknown;
}

export type Columns = Column[];

export interface DatasourceParams {
  filters: Record<string, unknown>;
  limit: number;
  orders: { order?: string; sort?: string };
  page: number;
  where: Record<string, unknown>;
}

export interface DatasourceResult<T = any> {
  count?: number;
  list?: T[];
}

/** 取一页数据。返回数组表示不分页，返回 { list, count } 表示分页 */
export type DatasourceFunction = (
  params: DatasourceParams,
) => Promise<any[] | DatasourceResult | undefined>;

export interface DropdownItem {
  command?: number | string;
  danger?: boolean;
  disabled?: boolean;
  divided?: boolean;
  icon?: unknown;
  title?: string;
  [key: string]: unknown;
}

export interface TabItem {
  label?: string;
  name: number | string;
  [key: string]: unknown;
}

export interface AvatarItem {
  avatar?: string;
  label?: string;
  [key: string]: unknown;
}

/** 以下几个只在类型标注里出现，宽松定义即可 */
export type EleModalProps = Record<string, unknown>;
export type EleDropdownProps = Record<string, unknown>;
export type ElePaginationProps = Record<string, unknown>;
export type EleUploadListProps = Record<string, unknown>;
export type EleFileListProps = Record<string, unknown>;
export type EleImageViewerProps = Record<string, unknown>;
export type EleUploadListInstance = any;
export type EleDropdownInstance = any;
export type ElEmptyProps = Record<string, unknown>;
export type ElIconProps = Record<string, unknown>;
export type TabItemEventOption = Record<string, any>;
export type ItemContextMenuOption = Record<string, any>;
export type ButtonItem = Record<string, any>;
export type ButtonDropdownItem = Record<string, any>;

export interface FileItem {
  [key: string]: any;
  name?: string;
  url?: string;
}

export interface UploadItem {
  [key: string]: any;
  file?: File;
  key: number | string;
  name?: string;
  progress?: number;
  status?: 'done' | 'exception' | 'uploading' | undefined;
  url?: string;
}

export type StyleValue = CSSProperties | string;
