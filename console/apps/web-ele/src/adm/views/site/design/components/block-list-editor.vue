<!--
  首页装修 → 通用条目编辑器（2.5.0.0）

  官网新增的一批栏目（机房节点、客户评价、资质证书、常见问题……）数据形状都是
  「一组条目，每条几个字段」。与其每个栏目手写一张表格，不如按字段定义生成表单：
  加一个栏目只需要在 block-schemas.ts 里加一段定义。

  存储：site_blocks 里一行，block_key = schema.key，payload 是条目数组
  （schema.single 时是单个对象，如顶部公告条）。校验和规整在后端
  biz/handler/sitecms/storefront_blocks.go，这里的条数上限、字数上限只是提前拦一下。

  「没配就不显示」：一条都没有时保存的是空数组，官网对应栏目整块隐藏。
-->
<template>
  <div class="ble">
    <el-alert
      v-if="schema.tip"
      type="info"
      :closable="false"
      show-icon
      class="ble-tip"
    >
      {{ schema.tip }}
    </el-alert>

    <div v-if="!rows.length" class="ble-empty">
      还没有内容，官网上这个栏目不会显示。
    </div>

    <div v-for="(row, i) in rows" :key="row.__k" class="ble-row">
      <div class="ble-row-head">
        <b>{{ schema.single ? schema.name : `第 ${i + 1} 条` }}</b>
        <span v-if="!schema.single" class="ble-row-ops">
          <el-button link :disabled="i === 0" @click="move(i, -1)"
            >上移</el-button
          >
          <el-button link :disabled="i === rows.length - 1" @click="move(i, 1)"
            >下移</el-button
          >
          <el-button link type="danger" @click="rows.splice(i, 1)"
            >删除</el-button
          >
        </span>
        <el-button v-else link type="danger" @click="rows.splice(i, 1)"
          >删除内容</el-button
        >
      </div>
      <div class="ble-grid">
        <div
          v-for="f in schema.fields"
          :key="f.key"
          class="ble-field"
          :class="{ wide: f.wide || f.type === 'map' || f.type === 'links' }"
        >
          <label>
            {{ f.label }}
            <span v-if="f.required" class="ble-req">*</span>
          </label>

          <el-input
            v-if="f.type === 'text'"
            v-model="row[f.key]"
            :maxlength="f.max"
            :placeholder="f.placeholder"
            :show-word-limit="!!f.max && f.max >= 20"
          />
          <el-input
            v-else-if="f.type === 'textarea'"
            v-model="row[f.key]"
            type="textarea"
            :rows="3"
            :maxlength="f.max"
            :placeholder="f.placeholder"
            show-word-limit
          />
          <el-switch v-else-if="f.type === 'switch'" v-model="row[f.key]" />
          <el-color-picker
            v-else-if="f.type === 'color'"
            v-model="row[f.key]"
            color-format="hex"
          />
          <el-input
            v-else-if="f.type === 'tags'"
            v-model="row[f.key]"
            :placeholder="f.placeholder || '用逗号分隔，最多 3 个'"
          />
          <el-select
            v-else-if="f.type === 'icon'"
            v-model="row[f.key]"
            filterable
            allow-create
            clearable
            default-first-option
            placeholder="选内置图标，或粘贴图片地址；不选用默认图标"
          >
            <el-option
              v-for="o in BUILTIN_ICONS"
              :key="o.value"
              :label="o.label"
              :value="o.value"
            >
              <span class="ble-icon-opt">
                <img :src="`/_sf/img/${o.value}.webp`" alt="" />{{ o.label }}
              </span>
            </el-option>
          </el-select>
          <ImageField
            v-else-if="f.type === 'image'"
            v-model="row[f.key]"
            :height="96"
            :placeholder="f.placeholder || '上传图片'"
          />
          <el-input
            v-else-if="f.type === 'links'"
            v-model="row[f.key]"
            type="textarea"
            :rows="4"
            placeholder="每行一个链接：名称 | 地址，例如&#10;云服务器 | /products.html&#10;帮助中心 | /help/"
          />
          <!-- 机房在世界地图上的位置：点一下地图就定位，也可以直接填数字 -->
          <div v-else-if="f.type === 'map'" class="ble-map-wrap">
            <div class="ble-map" @click="(e) => pickPos(e, row)">
              <img :src="MAP_IMG" alt="" draggable="false" />
              <i
                v-for="(o, k) in rows"
                :key="k"
                class="ble-pin"
                :class="{ on: o === row }"
                :style="{ left: (o.x || 0) + '%', top: (o.y || 0) + '%' }"
              ></i>
            </div>
            <div class="ble-map-side">
              <span>横向 %</span>
              <el-input-number
                v-model="row.x"
                :min="0"
                :max="100"
                :step="0.5"
                :precision="1"
                size="small"
                controls-position="right"
              />
              <span>纵向 %</span>
              <el-input-number
                v-model="row.y"
                :min="0"
                :max="100"
                :step="0.5"
                :precision="1"
                size="small"
                controls-position="right"
              />
              <small
                >在左边地图上点一下就能定位；蓝点是这一条，灰点是其它机房。</small
              >
            </div>
          </div>
          <small v-if="f.help" class="ble-help">{{ f.help }}</small>
        </div>
      </div>
    </div>

    <div class="ble-foot">
      <el-button
        v-if="!schema.single"
        :icon="Plus"
        :disabled="rows.length >= schema.max"
        @click="add"
      >
        添加一条（最多 {{ schema.max }} 条）
      </el-button>
      <el-button v-if="schema.single && !rows.length" :icon="Plus" @click="add"
        >添加</el-button
      >
      <el-button type="primary" :loading="saving" @click="save">保存</el-button>
    </div>
  </div>
</template>

<script lang="ts" setup>
  import { ref, watch } from 'vue';
  import { Plus } from '@element-plus/icons-vue';
  import { KitMessage } from '#/admin/kit';
  import { saveBlock, type SiteBlock } from '@/api/smart/site-cms';
  import ImageField from './image-field.vue';
  import { BUILTIN_ICONS, type BlockSchema } from './block-schemas';

  const props = defineProps<{
    schema: BlockSchema;
    /** 库里现有的这一块；没有就是还没配过 */
    block?: SiteBlock;
  }>();
  const emit = defineEmits<{ (e: 'saved'): void }>();

  type Row = Record<string, any>;
  // 官网内置的世界地图（后端 /_sf/ 提供）。写成变量而不是模板里的静态 src：
  // 静态的站内绝对路径会被构建工具当成要打包的资源去解析，而它不在前端仓库里。
  const MAP_IMG = '/_sf/img/worldmap.webp';
  const rows = ref<Row[]>([]);
  const saving = ref(false);
  let seq = 0;

  /** 库里的一条 → 表单里的一行（标签、链接这两种在表单里是文本） */
  function toRow(item: Row): Row {
    const row: Row = { __k: ++seq };
    for (const f of props.schema.fields) {
      const v = item?.[f.key];
      if (f.type === 'tags') row[f.key] = Array.isArray(v) ? v.join('，') : '';
      else if (f.type === 'links')
        row[f.key] = Array.isArray(v)
          ? v.map((l: Row) => `${l.title} | ${l.url}`).join('\n')
          : '';
      else if (f.type === 'switch') row[f.key] = !!v;
      else if (f.type === 'map') {
        row.x = Number(item?.x) || 0;
        row.y = Number(item?.y) || 0;
      } else row[f.key] = v ?? '';
    }
    return row;
  }

  /** 表单里的一行 → 要存的一条 */
  function toItem(row: Row): Row {
    const item: Row = {};
    for (const f of props.schema.fields) {
      const v = row[f.key];
      if (f.type === 'tags')
        item[f.key] = String(v || '')
          .split(/[,，、]/)
          .map((s) => s.trim())
          .filter(Boolean);
      else if (f.type === 'links')
        item[f.key] = String(v || '')
          .split('\n')
          .map((line) => {
            const i = line.indexOf('|');
            return i < 0
              ? { title: '', url: '' }
              : {
                  title: line.slice(0, i).trim(),
                  url: line.slice(i + 1).trim()
                };
          })
          .filter((l) => l.title && l.url);
      else if (f.type === 'map') {
        item.x = Number(row.x) || 0;
        item.y = Number(row.y) || 0;
      } else if (f.type === 'switch') item[f.key] = !!v;
      else item[f.key] = typeof v === 'string' ? v.trim() : (v ?? '');
    }
    return item;
  }

  watch(
    () => props.block,
    (b) => {
      const p = b?.payload;
      if (props.schema.single) {
        const has = p && typeof p === 'object' && !Array.isArray(p);
        // 单个对象：关键字段为空就当没配
        const key = props.schema.fields.find((f) => f.required)?.key;
        rows.value = has && (!key || p[key]) ? [toRow(p)] : [];
      } else {
        rows.value = Array.isArray(p) ? p.map(toRow) : [];
      }
    },
    { immediate: true }
  );

  function add() {
    if (rows.value.length >= props.schema.max) return;
    rows.value.push(toRow(props.schema.blank ? props.schema.blank() : {}));
  }

  function move(i: number, d: number) {
    const j = i + d;
    if (j < 0 || j >= rows.value.length) return;
    const list = rows.value;
    [list[i], list[j]] = [list[j], list[i]];
  }

  function pickPos(e: MouseEvent, row: Row) {
    const box = (e.currentTarget as HTMLElement).getBoundingClientRect();
    row.x = Math.round(((e.clientX - box.left) / box.width) * 1000) / 10;
    row.y = Math.round(((e.clientY - box.top) / box.height) * 1000) / 10;
  }

  async function save() {
    // 必填项没填的行提示出来，不要悄悄丢掉
    for (let i = 0; i < rows.value.length; i++) {
      for (const f of props.schema.fields) {
        if (f.required && !String(rows.value[i][f.key] ?? '').trim()) {
          KitMessage.error(
            props.schema.single
              ? `请填写「${f.label}」`
              : `第 ${i + 1} 条的「${f.label}」还没填`
          );
          return;
        }
      }
    }
    const items = rows.value.map(toItem);
    const payload = props.schema.single ? (items[0] ?? {}) : items;
    saving.value = true;
    try {
      await saveBlock({
        id: props.block?.id,
        block_key: props.schema.key,
        name: props.schema.name,
        payload,
        scope: 'home',
        sort: props.schema.sort,
        status: 1
      });
      KitMessage.success('已保存，官网刷新即生效');
      emit('saved');
    } catch (e: any) {
      KitMessage.error(e.message || '保存失败');
    } finally {
      saving.value = false;
    }
  }
</script>

<style scoped>
  .ble-tip {
    margin-bottom: 14px;
  }
  .ble-empty {
    padding: 28px 0;
    text-align: center;
    color: var(--el-text-color-secondary);
    border: 1px dashed var(--el-border-color);
    border-radius: 8px;
  }
  .ble-row {
    border: 1px solid var(--el-border-color-light);
    border-radius: 8px;
    padding: 12px 16px 4px;
    margin-bottom: 12px;
  }
  .ble-row-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    margin-bottom: 8px;
    font-size: 14px;
  }
  .ble-grid {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 4px 20px;
  }
  .ble-field {
    display: flex;
    flex-direction: column;
    gap: 4px;
    margin-bottom: 10px;
    min-width: 0;
  }
  .ble-field.wide {
    grid-column: 1 / -1;
  }
  .ble-field label {
    font-size: 13px;
    color: var(--el-text-color-regular);
  }
  .ble-req {
    color: var(--el-color-danger);
  }
  .ble-help {
    color: var(--el-text-color-secondary);
    line-height: 1.5;
  }
  .ble-icon-opt {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .ble-icon-opt img {
    width: 24px;
    height: 24px;
    object-fit: contain;
  }
  .ble-map-wrap {
    display: flex;
    gap: 16px;
    align-items: flex-start;
  }
  .ble-map {
    position: relative;
    flex: 1;
    max-width: 520px;
    aspect-ratio: 1400 / 741;
    background: var(--el-fill-color-light);
    border: 1px solid var(--el-border-color-light);
    border-radius: 8px;
    cursor: crosshair;
    overflow: hidden;
  }
  .ble-map img {
    width: 100%;
    height: 100%;
    object-fit: fill;
    pointer-events: none;
    user-select: none;
  }
  .ble-pin {
    position: absolute;
    width: 10px;
    height: 10px;
    margin: -5px 0 0 -5px;
    border-radius: 50%;
    background: var(--el-text-color-placeholder);
    box-shadow: 0 0 0 2px #fff;
    pointer-events: none;
  }
  .ble-pin.on {
    background: var(--el-color-primary);
    width: 14px;
    height: 14px;
    margin: -7px 0 0 -7px;
    z-index: 1;
  }
  .ble-map-side {
    display: grid;
    grid-template-columns: auto 1fr;
    gap: 8px 10px;
    align-items: center;
    width: 220px;
    font-size: 13px;
    color: var(--el-text-color-regular);
  }
  .ble-map-side small {
    grid-column: 1 / -1;
    color: var(--el-text-color-secondary);
    line-height: 1.6;
  }
  .ble-foot {
    display: flex;
    gap: 10px;
    margin-top: 14px;
  }
  @media (max-width: 768px) {
    .ble-grid {
      grid-template-columns: 1fr;
    }
    .ble-map-wrap {
      flex-direction: column;
    }
  }
</style>
