<script lang="ts" setup>
import type { Contact, ContactRegistrar } from '#/api/domain';

import { computed, reactive, ref, watch } from 'vue';

import { ElDialog, ElMessage } from 'element-plus';

import { submitContact } from '#/api/domain';
import { t } from '#/console/i18n';

import { CONTACT_TYPE, DOC_KIND } from './shared';

/**
 * 提交实名：把一个信息模板交给一个注册商审核。
 * 要再填一次完整证件号（平台只存了掩码），注册商要证件照的按它要的几张传。
 * 证件照只在这次请求里转交注册商，平台不保存。
 */
const props = defineProps<{
  contact: Contact | null;
  registrar: ContactRegistrar | null;
}>();
const emit = defineEmits<{ done: [Contact] }>();
const open = defineModel<boolean>({ default: false });

const ONE_MAX = 2 * 1024 * 1024;
const ALL_MAX = 4 * 1024 * 1024;
const ACCEPT = '.jpg,.jpeg,.png,.pdf,image/jpeg,image/png,application/pdf';

const idNumber = ref('');
const files = reactive<Record<string, File | undefined>>({});
const error = ref('');
const busy = ref(false);

const kinds = computed(() =>
  props.registrar?.need_documents ? (props.registrar.document_kinds ?? []) : [],
);

watch(open, (v) => {
  if (!v) return;
  idNumber.value = '';
  error.value = '';
  for (const k of Object.keys(files)) Reflect.deleteProperty(files, k);
});

function pick(kind: string, e: Event) {
  const input = e.target as HTMLInputElement;
  const f = input.files?.[0];
  error.value = '';
  if (!f) {
    Reflect.deleteProperty(files, kind);
    return;
  }
  if (!/\.(?:jpe?g|png|pdf)$/i.test(f.name)) {
    error.value = t('只能传 JPG、PNG 或 PDF');
    input.value = '';
    return;
  }
  if (f.size > ONE_MAX) {
    error.value = t('「{name}」超过 2MB，压缩后再传', { name: f.name });
    input.value = '';
    return;
  }
  files[kind] = f;
}

const sizeText = (n: number) =>
  n >= 1024 * 1024
    ? `${(n / 1024 / 1024).toFixed(1)} MB`
    : `${Math.ceil(n / 1024)} KB`;

async function submit() {
  if (!props.contact || !props.registrar) return;
  error.value = '';
  if (!idNumber.value.trim()) {
    error.value = t('请填写完整的证件号');
    return;
  }
  const picked: Record<string, File> = {};
  for (const k of kinds.value) {
    const f = files[k];
    if (!f) {
      error.value = t('还没有选{what}', { what: t(DOC_KIND[k] ?? k) });
      return;
    }
    picked[k] = f;
  }
  const all = Object.values(picked).reduce((n, f) => n + f.size, 0);
  if (all > ALL_MAX) {
    error.value = t('几张证件加起来超过 4MB，压缩后再传');
    return;
  }
  busy.value = true;
  try {
    const next = await submitContact(props.contact.id, {
      files: picked,
      idNumber: idNumber.value.trim(),
      registrar: props.registrar.registrar,
    });
    const st = next?.registrars?.find(
      (r) => r.registrar === props.registrar?.registrar,
    )?.status;
    ElMessage.success(
      st === 'approved'
        ? t('实名已通过')
        : st === 'rejected'
          ? t('已提交，注册商没有通过，原因见列表')
          : t('已提交，等注册商审核'),
    );
    open.value = false;
    emit('done', next);
  } catch {
    /* 证件不合要求、证件号对不上、注册商拒绝等原因已由请求层提示 */
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <ElDialog v-model="open" append-to-body :title="t('提交实名')" width="520px">
    <form v-if="contact && registrar" class="vf" @submit.prevent="submit">
      <div class="vf-who">
        <b>{{ contact.owner }}</b>
        <span class="sc-muted sc-small">
          {{
            t('{type}，提交给{registrar}审核', {
              registrar: registrar.registrar_title || registrar.registrar,
              type: t(CONTACT_TYPE[contact.type] ?? contact.type),
            })
          }}
        </span>
      </div>

      <p
        v-if="registrar.status === 'rejected' && registrar.reason"
        class="dm-note dm-note--bad vf-note"
      >
        {{ t('上次没通过：{reason}', { reason: registrar.reason }) }}
      </p>

      <div class="dm-label">
        {{
          contact.type === 'enterprise' ? t('统一社会信用代码') : t('证件号码')
        }}
      </div>
      <input
        v-model="idNumber"
        autocomplete="off"
        class="fm-input"
        :placeholder="
          contact.id_number_masked
            ? t('完整填写，要和模板里的一致（{no}）', {
                no: contact.id_number_masked,
              })
            : t('完整填写')
        "
        spellcheck="false"
      />

      <template v-if="kinds.length > 0">
        <div class="dm-label">{{ t('证件照片') }}</div>
        <label v-for="k in kinds" :key="k" class="vf-file">
          <span class="vf-kind">{{ t(DOC_KIND[k] ?? k) }}</span>
          <span class="vf-name" :class="{ 'sc-muted': !files[k] }">
            {{
              files[k]
                ? `${files[k]!.name} (${sizeText(files[k]!.size)})`
                : t('还没有选择')
            }}
          </span>
          <span class="sc-btn sc-btn--sm">{{ t('选择文件') }}</span>
          <input :accept="ACCEPT" type="file" @change="pick(k, $event)" />
        </label>
        <p class="dm-hint">
          {{
            t(
              'JPG、PNG 或 PDF，每张不超过 2MB，合计不超过 4MB。照片只转交注册商审核，平台不保存。',
            )
          }}
        </p>
      </template>
      <p v-else class="dm-hint">
        {{ t('这个注册商不用传证件照片，核对证件号即可。') }}
      </p>

      <p v-if="error" class="fm-err">{{ error }}</p>
      <div class="dm-foot">
        <button class="sc-btn" type="button" @click="open = false">
          {{ t('取消') }}
        </button>
        <button class="sc-btn sc-btn--pri" :disabled="busy" type="submit">
          {{ busy ? t('提交中') : t('提交审核') }}
        </button>
      </div>
    </form>
  </ElDialog>
</template>

<style scoped>
.vf {
  font-size: 14px;
}

.vf-who {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding-bottom: 12px;
  border-bottom: 1px solid var(--sc-split);
}

.vf-who b {
  font-size: 16px;
  font-weight: 600;
}

.vf-note {
  margin-top: 12px;
}

.vf-file {
  display: flex;
  gap: 10px;
  align-items: center;
  padding: 8px 10px;
  margin-bottom: 8px;
  cursor: pointer;
  border: 1px dashed var(--sc-line);
  border-radius: var(--sc-radius);
}

.vf-file:hover {
  border-color: hsl(var(--primary));
}

.vf-file input {
  position: absolute;
  width: 1px;
  height: 1px;
  overflow: hidden;
  clip-path: inset(50%);
}

.vf-kind {
  flex: none;
  width: 72px;
  font-weight: 600;
}

:global(html[lang^='en'] .vf-kind) {
  width: 120px;
}

.vf-name {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  font-size: 13px;
  white-space: nowrap;
}
</style>
