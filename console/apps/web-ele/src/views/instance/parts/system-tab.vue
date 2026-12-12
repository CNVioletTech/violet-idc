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
    await ElMessageBox.alert(pwd, title, { confirmButtonText: '复制并关闭' });
    await navigator.clipboard?.writeText(pwd);
    ElMessage.success('已复制密码');
  } catch {
    /* 直接关掉弹窗 */
  }
}

async function doReinstall() {
  if (props.rescuing) return;
  const img = images.value.find((i) => i.id === picked.value);
  if (!img) {
    ElMessage.warning('先选一个系统版本');
    return;
  }
  try {
    await ElMessageBox.prompt(
      `重装为「${img.name}」会清空系统盘上的全部数据，数据盘不受影响。确认的话，请输入实例名称 ${props.name}`,
      '重装系统',
      {
        cancelButtonText: '取消',
        confirmButtonText: '清空系统盘并重装',
        inputErrorMessage: '名称不一致',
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
      await showPassword('已开始重装。新系统的密码（只显示这一次）', pwd);
    else ElMessage.success('已开始重装，一般几分钟内完成');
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
    ElMessage.warning('请先选一个镜像');
    return;
  }
  busy.value = true;
  try {
    await (action === 'attach'
      ? attachIso(props.id, isoPick.value)
      : detachIso(props.id));
    ElMessage.success(
      action === 'attach' ? '已挂载，重启实例后可以从光驱启动' : '已卸载',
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
        ? '实例会重启进入救援系统，原来的系统盘以数据盘的形式挂载，修好后记得退出救援。'
        : '实例会重启回到原来的系统。',
      enter ? '进入救援系统' : '退出救援系统',
      {
        cancelButtonText: '取消',
        confirmButtonText: enter ? '进入救援' : '退出救援',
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
      await showPassword('已进入救援系统。临时密码（只显示这一次）', pwd);
    else ElMessage.success(enter ? '已发送进入救援指令' : '已发送退出救援指令');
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
        重装系统
        <span v-if="osName">当前系统 <OsIcon :name="osName" /></span>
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
        <!-- 「建议先创建快照」只在这台能建快照时写（#110 S2） -->
        <p class="sy-warn">
          重装会清空系统盘上的全部数据，数据盘不受影响。<template
            v-if="caps.snapshot"
            >建议先创建快照。</template
          >
        </p>
        <p v-if="rescuing" class="sy-warn sy-rescue">
          {{ RESCUE_TIP }}：在救援系统里不能重装，先在下面退出救援。
        </p>
        <button
          class="sc-btn sy-danger"
          :disabled="busy || !picked || rescuing"
          :title="rescuing ? RESCUE_TIP : undefined"
          type="button"
          @click="doReinstall"
        >
          重装系统
        </button>
      </div>
      <p v-else-if="!loading" class="tb-none">
        没有取到可用的系统镜像，请稍后再试或提交工单。
      </p>
    </div>

    <div v-if="caps.iso" class="tb-blk">
      <h3>光驱（ISO）</h3>
      <div class="sy-pad">
        <p class="sc-muted sy-desc">
          把安装镜像挂到实例的光驱上，用来自己装系统或加载驱动。当前挂载：
          <b>{{ isoCurrent || '没有挂载' }}</b>
        </p>
        <div class="sy-row">
          <select
            v-model="isoPick"
            aria-label="选择镜像"
            class="fm-input sy-iso"
          >
            <option value="">
              {{ isos.length > 0 ? '选择镜像' : '没有可用的镜像' }}
            </option>
            <option v-for="i in isos" :key="i.id" :value="i.id">
              {{ i.name
              }}{{
                isoSize(i.size_bytes) ? `（${isoSize(i.size_bytes)}）` : ''
              }}
            </option>
          </select>
          <button
            class="sc-btn"
            :disabled="busy || !isoPick"
            type="button"
            @click="doIso('attach')"
          >
            挂载
          </button>
          <button
            class="sc-btn"
            :disabled="busy || !isoCurrent"
            type="button"
            @click="doIso('detach')"
          >
            卸载
          </button>
        </div>
      </div>
    </div>

    <div v-if="caps.rescue" class="tb-blk">
      <h3>
        救援系统
        <span v-if="rescuing" class="sc-tag sc-tag--rescue">救援中</span>
      </h3>
      <div class="sy-pad">
        <p class="sc-muted sy-desc">
          系统起不来、密码进不去时用：实例从一个临时系统启动，原来的系统盘作为数据盘挂上，可以进去修配置、拷数据。
        </p>
        <div class="sy-row">
          <button
            class="sc-btn"
            :disabled="busy || rescuing"
            :title="rescuing ? '已经在救援系统里' : undefined"
            type="button"
            @click="doRescue('enter')"
          >
            进入救援系统
          </button>
          <!-- 只有在救援系统里才能退出（#110 S8）：和「进入」反过来，停用时写原因 -->
          <button
            class="sc-btn"
            :disabled="busy || !rescuing"
            :title="rescuing ? undefined : '当前不在救援系统中'"
            type="button"
            @click="doRescue('exit')"
          >
            退出救援系统
          </button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.sy-pad {
  padding: 14px 16px 16px;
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
  padding: 9px 12px;
  font-weight: 600;
  cursor: pointer;
  background: hsl(var(--card));
  border: 1px solid hsl(var(--border));
  border-radius: 6px;
}

.sy-family.on,
.sy-versions button.on {
  color: hsl(var(--primary));
  background: hsl(var(--primary) / 9%);
  border-color: hsl(var(--primary));
  box-shadow: inset 0 0 0 1px hsl(var(--primary));
}

.sy-versions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 10px;
}

.sy-versions button {
  padding: 5px 14px;
  cursor: pointer;
  background: hsl(var(--card));
  border: 1px solid hsl(var(--border));
  border-radius: 6px;
}

.sy-warn {
  max-width: 820px;
  padding: 10px 12px;
  margin: 14px 0;
  font-size: 13px;
  color: #b4540a;
  background: #fdf1e3;
  border-radius: 6px;
}

.sy-danger:hover {
  color: #c62f2f;
  border-color: #c62f2f;
}

.sy-desc {
  max-width: 720px;
  margin-bottom: 12px;
  font-size: 13px;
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
</style>
