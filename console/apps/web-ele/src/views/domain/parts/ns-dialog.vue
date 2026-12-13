<script lang="ts" setup>
import type { Domain } from '#/api/domain';

import { computed, ref, watch } from 'vue';

import { ElDialog, ElMessage } from 'element-plus';

import { setNameServers } from '#/api/domain';
import { t } from '#/console/i18n';

import { batchSummary, manageable, parseServers, serversError } from './shared';

/**
 * 修改 DNS 服务器：一个或一批域名，改成注册商默认的，或者自己填 2 到 8 个。
 * 提交后是异步执行的，进度在操作记录里；这里只报「提交了几个、几个没提交成」。
 */
const props = defineProps<{ domains: Domain[] }>();
const emit = defineEmits<{ done: [] }>();
const open = defineModel<boolean>({ default: false });

const mode = ref<'custom' | 'default'>('default');
const text = ref('');
const error = ref('');
const busy = ref(false);

const todo = computed(() => props.domains.filter((d) => manageable(d)));
const skipped = computed(() => props.domains.length - todo.value.length);

watch(open, (v) => {
  if (!v) return;
  error.value = '';
  // 只改一个域名时带出它现在的设置；一批的各不相同，从默认开始
  const only = props.domains.length === 1 ? props.domains[0] : undefined;
  mode.value = only?.dns_mode === 'custom' ? 'custom' : 'default';
  text.value =
    only?.dns_mode === 'custom' ? (only.name_servers ?? []).join('\n') : '';
});

async function submit() {
  error.value = '';
  const servers = mode.value === 'custom' ? parseServers(text.value) : [];
  if (mode.value === 'custom') {
    error.value = serversError(servers);
    if (error.value) return;
  }
  busy.value = true;
  try {
    const results = await setNameServers(
      todo.value.map((d) => d.id),
      mode.value,
      servers,
    );
    const sum = batchSummary(results, t('已提交修改'));
    ElMessage[sum.failed > 0 ? 'warning' : 'success'](
      t('{summary}。生效要等注册商处理，进度看操作记录。', {
        summary: sum.text,
      }),
    );
    open.value = false;
    emit('done');
  } catch {
    /* 已提示 */
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <ElDialog
    v-model="open"
    append-to-body
    :title="t('修改 DNS 服务器')"
    width="520px"
  >
    <div class="ns">
      <p class="sc-muted sc-small">
        <template v-if="domains.length === 1">
          {{ domains[0]!.unicode_name }}
        </template>
        <template v-else>
          {{
            t('选中的 {n} 个域名改成同一组 DNS 服务器。', { n: domains.length })
          }}
        </template>
        <template v-if="skipped > 0">
          {{ t('其中 {n} 个现在的状态不能改，会跳过。', { n: skipped }) }}
        </template>
      </p>

      <div class="dm-radios ns-radios">
        <label class="dm-radio" :class="{ on: mode === 'default' }">
          <input v-model="mode" name="ns-mode" type="radio" value="default" />
          <span>
            <b>{{ t('注册商默认 DNS') }}</b
            ><br />
            <span class="sc-muted sc-small">{{
              t('可以用注册商自带的解析')
            }}</span>
          </span>
        </label>
        <label class="dm-radio" :class="{ on: mode === 'custom' }">
          <input v-model="mode" name="ns-mode" type="radio" value="custom" />
          <span>
            <b>{{ t('自定义') }}</b
            ><br />
            <span class="sc-muted sc-small">{{ t('解析交给别的服务商') }}</span>
          </span>
        </label>
      </div>

      <template v-if="mode === 'custom'">
        <textarea
          v-model="text"
          :aria-label="t('DNS 服务器')"
          class="dm-area"
          :placeholder="`${t(
            '一行一个，填 2 到 8 个，如',
          )}\nns1.example.com\nns2.example.com`"
          rows="4"
          spellcheck="false"
        ></textarea>
        <p class="dm-hint">
          {{
            t(
              '改成自定义后，注册商自带的解析记录不再生效，解析要到新的服务商那里设置。',
            )
          }}
        </p>
      </template>
      <p v-if="error" class="fm-err">{{ error }}</p>

      <div class="dm-foot">
        <button class="sc-btn" type="button" @click="open = false">
          {{ t('取消') }}
        </button>
        <button
          class="sc-btn sc-btn--pri"
          :disabled="busy || todo.length === 0"
          type="button"
          @click="submit"
        >
          {{ t('提交修改') }}
        </button>
      </div>
    </div>
  </ElDialog>
</template>

<style scoped>
.ns {
  font-size: 14px;
}

.ns-radios {
  grid-template-columns: repeat(2, minmax(0, 1fr));
  margin-top: 12px;
}

@media (width <= 640px) {
  .ns-radios {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
