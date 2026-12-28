<script lang="ts" setup>
import type { Capabilities, IsoImage, OsImage } from '#/api/instance';

import { computed, onMounted, ref } from 'vue';

import { ElMessage, ElMessageBox } from 'element-plus';

import {
  attachIso,
  detachIso,
  listIsos,
  listOsImages,
  reinstall,
  rescue,
} from '#/api/instance';
import { t } from '#/console/i18n';
import { compareVersionDesc, osFamily, OTHER_FAMILY } from '#/utils/os-family';

import OsIcon from './os-icon.vue';
import { RESCUE_TIP } from './shared';

/**
 * 系统：重装系统、光驱（挂载 ISO）、救援系统。
 * rescuing：实例在救援系统里（#110 B2，电源态 rescue）——重装停用并写原因，「进入救援」停用，「退出救援」能点；
 * 不在救援系统里时反过来，「退出救援」停用、写「当前不在救援系统中」（#110 S8）。
 */
const props = defineProps<{
  caps: Capabilities;
  id: number;
  name: string;
  osName?: string;
  rescuing?: boolean;
}>();
const emit = defineEmits<{ changed: [] }>();

const images = ref<OsImage[]>([]);
const loading = ref(true);
const busy = ref(false);
const family = ref('');
const picked = ref('');

/**
 * 系统族：和选购页同一套认法（utils/os-family.ts）。接口给的族名（ubuntu / windows）当上游族名用，
 * 没给时从镜像名认：Windows7、Windows10 都归 Windows，OpenEuler / openEuler 是一族。
 */
const nameOf = (img: OsImage) => osFamily(img.name, img.os);
const familyOf = (img: OsImage) => nameOf(img).family;
const versionOf = (img: OsImage) => nameOf(img).version;

const families = computed(() => {
  const list = [...new Set(images.value.map((i) => familyOf(i)))];
  return [
    ...list.filter((f) => f !== OTHER_FAMILY),
    ...list.filter((f) => f === OTHER_FAMILY),
  ];
});
/** 这一族的版本，从新到旧 */
const versions = computed(() =>
  images.value
    .filter((i) => familyOf(i) === family.value)
    .toSorted((a, b) => compareVersionDesc(versionOf(a), versionOf(b))),
);

function pickFamily(f: string) {
  family.value = f;
  picked.value = versions.value[0]?.id ?? '';
}

async function load() {
  loading.value = true;
  try {
    images.value = props.caps.reinstall ? await listOsImages(props.id) : [];
  } catch {
    images.value = [];
  }
  // 默认停在当前系统的那一族上
  const cur = props.osName ? osFamily(props.osName).family : '';
  const match =
    families.value.find((f) => f === cur) ?? families.value[0] ?? '';
  if (match) pickFamily(match);
  loading.value = false;
}

async function showPassword(title: string, pwd: string) {
  try {
    await ElMessageBox.alert(pwd, title, {
      confirmButtonText: t('复制并关闭'),
      // 密码用等宽字、放在灰边框里，和访问密钥「只显示一次的 Secret」一个样（样式在本文件末尾）
      customClass: 'sy-pwd-box',
    });
    await navigator.clipboard?.writeText(pwd);
    ElMessage.success(t('已复制密码'));
  } catch {
    /* 直接关掉弹窗 */
  }
}

async function doReinstall() {
  if (props.rescuing) return;
  const img = images.value.find((i) => i.id === picked.value);
  if (!img) {
    ElMessage.warning(t('先选一个系统版本'));
    return;
  }
  try {
    await ElMessageBox.prompt(
      t(
        '重装为「{image}」会清空系统盘上的全部数据。部分机型重装时会整机重建，这台机器的快照也会一起删除；重要数据请先备份到这台机器以外的地方。确认的话，请输入实例名称 {name}',
        { image: img.name, name: props.name },
      ),
      t('重装系统'),
      {
        cancelButtonText: t('取消'),
        confirmButtonText: t('清空系统盘并重装'),
        inputErrorMessage: t('名称不一致'),
        inputPlaceholder: props.name,
        inputValidator: (v) => v === props.name,
        type: 'warning',
      },
    );
  } catch {
    return;
  }
  busy.value = true;
  try {
    const pwd = await reinstall(props.id, img.id);
    emit('changed');
    if (pwd)
      await showPassword(t('已开始重装。新系统的密码（只显示这一次）'), pwd);
    else ElMessage.success(t('已开始重装，一般几分钟内完成'));
  } catch {
    /* 已提示 */
  } finally {
    busy.value = false;
  }
}

/* ---------- 光驱（ISO） ---------- */
const isos = ref<IsoImage[]>([]);
const isoCurrent = ref('');
const isoPick = ref('');
const isoSize = (n: number) =>
  n > 0 ? `${(n / 1024 ** 3).toFixed(n >= 1024 ** 3 ? 1 : 2)} GB` : '';

async function loadIsos() {
  try {
    const d = await listIsos(props.id);
    isos.value = d.list;
    isoCurrent.value = d.current;
  } catch {
    isos.value = [];
  }
}

async function doIso(action: 'attach' | 'detach') {
  if (action === 'attach' && !isoPick.value) {
    ElMessage.warning(t('请先选一个镜像'));
    return;
  }
  busy.value = true;
  try {
    await (action === 'attach'
      ? attachIso(props.id, isoPick.value)
      : detachIso(props.id));
    ElMessage.success(
      action === 'attach' ? t('已挂载，重启实例后可以从光驱启动') : t('已卸载'),
    );
    emit('changed');
    await loadIsos();
  } catch {
    /* 已提示 */
  } finally {
    busy.value = false;
  }
}

async function doRescue(action: 'enter' | 'exit') {
  const enter = action === 'enter';
  try {
    await ElMessageBox.confirm(
      enter
        ? t(
            '实例会重启进入救援系统，原来的系统盘以数据盘的形式挂载，修好后记得退出救援。',
          )
        : t('实例会重启回到原来的系统。'),
      enter ? t('进入救援系统') : t('退出救援系统'),
      {
        cancelButtonText: t('取消'),
        confirmButtonText: enter ? t('进入救援') : t('退出救援'),
        type: 'warning',
      },
    );
  } catch {
    return;
  }
  busy.value = true;
  try {
    const pwd = await rescue(props.id, action);
    emit('changed');
    if (enter && pwd)
      await showPassword(t('已进入救援系统。临时密码（只显示这一次）'), pwd);
    else
      ElMessage.success(
        enter ? t('已发送进入救援指令') : t('已发送退出救援指令'),
      );
  } catch {
    /* 已提示 */
  } finally {
    busy.value = false;
  }
}

onMounted(() => {
  load();
  if (props.caps.iso) loadIsos();
});
</script>

<template>
  <div v-loading="loading">
    <div v-if="caps.reinstall" class="tb-blk">
      <h3>
        {{ t('重装系统') }}
        <span v-if="osName">{{ t('当前系统') }} <OsIcon :name="osName" /></span>
      </h3>
      <div v-if="images.length > 0" class="sy-pad">
        <div class="sy-families">
          <button
            v-for="f in families"
            :key="f"
            class="sy-family"
            :class="{ on: family === f }"
            type="button"
            @click="pickFamily(f)"
          >
            <OsIcon :name="f" :size="22" />
          </button>
        </div>
        <div class="sy-versions">
          <button
            v-for="v in versions"
            :key="v.id"
            :class="{ on: picked === v.id }"
            type="button"
            @click="picked = v.id"
          >
            {{ versionOf(v) }}
          </button>
        </div>
        <!-- 不打包票：有的机型重装是整机销毁重建，快照、挂在机器上的盘一起没。页面分不出是哪种机型，所以不写哪块盘没事，也不劝人先建快照 -->
        <p class="sc-alert sc-alert--warn sy-warn">
          <span>{{
            t(
              '重装会清空系统盘上的全部数据。部分机型重装时会整机重建，快照也会一起删除；重要数据请先备份到这台机器以外的地方。',
            )
          }}</span>
        </p>
        <p v-if="rescuing" class="sc-alert sc-alert--warn sy-warn sy-rescue">
          {{
            t('救援中，先退出救援：在救援系统里不能重装，先在下面退出救援。')
          }}
        </p>
        <button
          class="sc-btn sy-danger"
          :disabled="busy || !picked || rescuing"
          :title="rescuing ? t(RESCUE_TIP) : undefined"
          type="button"
          @click="doReinstall"
        >
          {{ t('重装系统') }}
        </button>
      </div>
      <p v-else-if="!loading" class="tb-none">
        {{ t('没有取到可用的系统镜像，请稍后再试或提交工单。') }}
      </p>
    </div>

    <div v-if="caps.iso" class="tb-blk">
      <h3>{{ t('光驱（ISO）') }}</h3>
      <div class="sy-pad">
        <p class="sc-muted sy-desc">
          {{
            t(
              '把安装镜像挂到实例的光驱上，用来自己装系统或加载驱动。当前挂载：',
            )
          }}
          <b>{{ isoCurrent || t('没有挂载') }}</b>
        </p>
        <div class="sy-row">
          <select
            v-model="isoPick"
            :aria-label="t('选择镜像')"
            class="fm-input sy-iso"
          >
            <option value="">
              {{ isos.length > 0 ? t('选择镜像') : t('没有可用的镜像') }}
            </option>
            <option v-for="i in isos" :key="i.id" :value="i.id">
              {{ i.name
              }}{{
                isoSize(i.size_bytes)
                  ? t('（{size}）', { size: isoSize(i.size_bytes) })
                  : ''
              }}
            </option>
          </select>
          <button
            class="sc-btn"
            :disabled="busy || !isoPick"
            type="button"
            @click="doIso('attach')"
          >
            {{ t('挂载') }}
          </button>
          <button
            class="sc-btn"
            :disabled="busy || !isoCurrent"
            type="button"
            @click="doIso('detach')"
          >
            {{ t('卸载') }}
          </button>
        </div>
      </div>
    </div>

    <div v-if="caps.rescue" class="tb-blk">
      <h3>
        {{ t('救援系统') }}
        <span v-if="rescuing" class="sc-tag sc-tag--rescue">{{
          t('救援中')
        }}</span>
      </h3>
      <div class="sy-pad">
        <p class="sc-muted sy-desc">
          {{
            t(
              '系统起不来、密码进不去时用：实例从一个临时系统启动，原来的系统盘作为数据盘挂上，可以进去修配置、拷数据。',
            )
          }}
        </p>
        <div class="sy-row">
          <button
            class="sc-btn"
            :disabled="busy || rescuing"
            :title="rescuing ? t('已经在救援系统里') : undefined"
            type="button"
            @click="doRescue('enter')"
          >
            {{ t('进入救援系统') }}
          </button>
          <!-- 只有在救援系统里才能退出（#110 S8）：和「进入」反过来，停用时写原因 -->
          <button
            class="sc-btn"
            :disabled="busy || !rescuing"
            :title="rescuing ? undefined : t('当前不在救援系统中')"
            type="button"
            @click="doRescue('exit')"
          >
            {{ t('退出救援系统') }}
          </button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.sy-pad {
  padding: 16px;
}

.sy-families {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(150px, 1fr));
  gap: 8px;
  max-width: 820px;
}

.sy-family {
  display: flex;
  align-items: center;
  min-width: 0;
  padding: 9px 12px;
  font-weight: 600;
  cursor: pointer;
  background: hsl(var(--card));
  border: 1px solid var(--sc-line);
  border-radius: var(--sc-radius);
  transition:
    color 0.2s,
    border-color 0.2s;
}

.sy-family:hover,
.sy-versions button:hover {
  color: hsl(var(--primary) / 80%);
  border-color: hsl(var(--primary) / 80%);
}

/* 选中：只描主色边，不铺底色 */
.sy-family.on,
.sy-versions button.on {
  color: hsl(var(--primary));
  border-color: hsl(var(--primary));
}

.sy-versions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 10px;
}

.sy-versions button {
  padding: 4px 15px;
  cursor: pointer;
  background: hsl(var(--card));
  border: 1px solid var(--sc-line);
  border-radius: var(--sc-radius);
  transition:
    color 0.2s,
    border-color 0.2s;
}

/* 提示条的颜色用公共的 sc-alert--warn，这里只管宽度和上下间距 */
.sy-warn {
  max-width: 820px;
  margin: 14px 0;
}

.sy-warn + .sy-warn {
  margin-top: -6px;
}

.sy-danger:hover {
  color: #ff4d4f;
  border-color: #ff4d4f;
}

.sy-desc {
  max-width: 720px;
  margin-bottom: 12px;
  font-size: 14px;
}

.sy-iso {
  width: 320px;
  max-width: 100%;
}

.sy-row {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

/* 救援中的小标签：样稿的带边框标签（紫） */
.tb-blk .sc-tag--rescue {
  color: #531dab;
  background: #f9f0ff;
  border-color: #d3adf7;
}

@media (width <= 640px) {
  .sy-families {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .sy-iso {
    width: 100%;
  }
}
</style>

<!-- 「密码只显示这一次」的确认框挂在 body 上，scoped 管不到：按自己起的类名写 -->
<style>
.sy-pwd-box .el-message-box__message {
  padding: 10px 12px;
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  font-size: 15px;
  overflow-wrap: anywhere;
  user-select: all;
  background: #fafafa;
  border: 1px solid #d9d9d9;
  border-radius: 2px;
}
</style>
