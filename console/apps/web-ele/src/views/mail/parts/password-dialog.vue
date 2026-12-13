<script lang="ts" setup>
import type { Mailbox, PasswordResult } from '#/api/mail';

import { computed, ref, watch } from 'vue';

import { ElDialog, ElMessage } from 'element-plus';

import { resetMailPassword } from '#/api/mail';
import { t } from '#/console/i18n';

import { boxName, copyText, passwordError } from './shared';

/**
 * 重置企业邮箱的管理员密码。两种办法：自己设一个，或者让平台生成一个。
 * 平台不保存邮箱密码：生成的密码只在这次的回包里出现一次，
 * 所以显示出来以后要客户点「我已记下」才能关，关掉就再也看不到了（只能再重置）。
 */
const props = defineProps<{ box: Mailbox }>();
const emit = defineEmits<{ done: [] }>();
const open = defineModel<boolean>({ default: false });

const mode = ref<'auto' | 'own'>('auto');
const password = ref('');
const again = ref('');
const show = ref(false);
const busy = ref(false);
const error = ref('');
/** 重置成功后的结果；平台生成时里面带着密码 */
const done = ref<null | PasswordResult>(null);

const account = computed(
  () => done.value?.admin_account || props.box.admin_account,
);

watch(open, (v) => {
  if (!v) return;
  mode.value = 'auto';
  password.value = '';
  again.value = '';
  show.value = false;
  error.value = '';
  done.value = null;
});

async function submit() {
  error.value = '';
  if (mode.value === 'own') {
    const problem = passwordError(password.value);
    if (problem) {
      error.value = t(problem);
      return;
    }
    if (password.value !== again.value) {
      error.value = t('两次填的密码不一样');
      return;
    }
  }
  busy.value = true;
  try {
    const r = await resetMailPassword(
      props.box.id,
      mode.value === 'own' ? password.value : '',
    );
    emit('done');
    password.value = '';
    again.value = '';
    if (r?.generated && r.password) {
      done.value = r;
    } else {
      ElMessage.success(t('管理员密码已重置'));
      open.value = false;
    }
  } catch {
    /* 密码不符合服务商的规则等原因已由请求层提示 */
  } finally {
    busy.value = false;
  }
}

async function copy(text: string, done: string) {
  if (await copyText(text)) ElMessage.success(t(done));
  else ElMessage.warning(t('复制失败，请手动选择复制'));
}

/** 生成的密码显示着的时候不让点遮罩、按 Esc 关掉：关了就再也看不到 */
const locked = computed(() => !!done.value);

function close() {
  done.value = null;
  open.value = false;
}
</script>

<template>
  <ElDialog
    v-model="open"
    append-to-body
    :close-on-click-modal="!locked"
    :close-on-press-escape="!locked"
    :show-close="!locked"
    :title="t('重置管理员密码')"
    width="500px"
  >
    <!-- 平台生成的密码：只显示这一次 -->
    <div v-if="done" class="mp">
      <p class="dm-note dm-note--warn">
        {{
          t(
            '新密码只显示这一次，平台不保存。请现在记下来；关掉以后看不到，只能再重置一次。',
          )
        }}
      </p>
      <div class="mp-kvs">
        <div class="dm-kv">
          <span>{{ t('管理员账号') }}</span>
          <span class="mb-copy">
            <code>{{ account }}</code>
            <button
              class="sc-link"
              type="button"
              @click="copy(account, '已复制账号')"
            >
              {{ t('复制') }}
            </button>
          </span>
        </div>
        <div class="dm-kv">
          <span>{{ t('新密码') }}</span>
          <span class="mb-copy">
            <code class="mp-pass">{{ done.password }}</code>
            <button
              class="sc-link"
              type="button"
              @click="copy(done.password!, '已复制密码')"
            >
              {{ t('复制') }}
            </button>
          </span>
        </div>
      </div>
      <p class="dm-hint">
        {{
          t(
            '用这个账号和密码登录网页邮箱，在里面添加其他成员。登录后建议改成自己的密码。',
          )
        }}
      </p>
      <div class="dm-foot">
        <button class="sc-btn sc-btn--pri" type="button" @click="close">
          {{ t('我已记下') }}
        </button>
      </div>
    </div>

    <div v-else class="mp">
      <div class="mb-list">
        <div class="mb-list-row">
          <span>
            <b>{{ boxName(box) }}</b>
            <span class="sc-muted sc-small">
              {{
                t('管理员账号 {account}', {
                  account: box.admin_account || t('开通后才有'),
                })
              }}
            </span>
          </span>
        </div>
      </div>

      <div class="dm-label">{{ t('新密码怎么定') }}</div>
      <div class="dm-radios mp-radios">
        <label class="dm-radio" :class="{ on: mode === 'auto' }">
          <input v-model="mode" name="mp-mode" type="radio" value="auto" />
          <span>
            <b>{{ t('平台生成') }}</b
            ><br />
            <span class="sc-muted sc-small">{{
              t('随机密码，只显示一次')
            }}</span>
          </span>
        </label>
        <label class="dm-radio" :class="{ on: mode === 'own' }">
          <input v-model="mode" name="mp-mode" type="radio" value="own" />
          <span>
            <b>{{ t('自己设') }}</b
            ><br />
            <span class="sc-muted sc-small">{{
              t('8 到 32 位，要有字母和数字')
            }}</span>
          </span>
        </label>
      </div>

      <template v-if="mode === 'own'">
        <label class="dm-label" for="mp-pass">{{ t('新密码') }}</label>
        <div class="mp-row">
          <input
            id="mp-pass"
            v-model="password"
            autocomplete="new-password"
            class="fm-input"
            :type="show ? 'text' : 'password'"
          />
          <button class="sc-btn" type="button" @click="show = !show">
            {{ show ? t('隐藏') : t('显示') }}
          </button>
        </div>
        <label class="dm-label" for="mp-again">{{ t('再填一次') }}</label>
        <input
          id="mp-again"
          v-model="again"
          autocomplete="new-password"
          class="fm-input"
          :type="show ? 'text' : 'password'"
          @keyup.enter="submit"
        />
        <p class="dm-hint">
          {{
            t('不能有空格和中文。服务商可能还有自己的要求，不符合时会提示。')
          }}
        </p>
      </template>
      <p v-if="error" class="fm-err">{{ error }}</p>
      <p class="dm-hint">
        {{
          t(
            '重置后原来的管理员密码立即失效。平台不保存邮箱密码，忘了只能再重置。',
          )
        }}
      </p>

      <div class="dm-foot">
        <button class="sc-btn" type="button" @click="open = false">
          {{ t('取消') }}
        </button>
        <button
          class="sc-btn sc-btn--pri"
          :disabled="busy"
          type="button"
          @click="submit"
        >
          {{ mode === 'auto' ? t('生成新密码') : t('重置密码') }}
        </button>
      </div>
    </div>
  </ElDialog>
</template>

<style scoped>
.mp {
  font-size: 14px;
}

.mp-kvs {
  padding: 4px 14px;
  margin-top: 12px;
  border: 1px solid var(--sc-split);
  border-radius: var(--sc-radius);
}

.mp-pass {
  font-size: 16px !important;
  font-weight: 600;
  user-select: all;
}

.mp-radios {
  grid-template-columns: repeat(2, minmax(0, 1fr));
}

.mp label.dm-label {
  display: block;
}

.mp-row {
  display: flex;
  gap: 8px;
}

.mp-row .fm-input {
  flex: 1;
  min-width: 0;
}

@media (width <= 640px) {
  .mp-radios {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
