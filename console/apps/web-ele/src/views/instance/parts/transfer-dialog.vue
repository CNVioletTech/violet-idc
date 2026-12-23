<script lang="ts" setup>
import type { Transfer, TransferReason } from '#/api/transfer';

import { computed, onDeactivated, reactive, ref, watch } from 'vue';

import { ElDialog } from 'element-plus';

import { checkTransfer, createTransfer, reasonsOf } from '#/api/transfer';
import { t } from '#/console/i18n';
import { iconUrl } from '#/console/lines';

import { fmtDate } from './shared';

/**
 * 发起过户：把一台实例转给另一个账号。
 * 打开时先问后端这台能不能过户（预检），不能的话把原因全列出来、不让填；
 * 能的话填对方的账号、手机或邮箱。对方接受之后才生效，之前可以撤回。
 */
const props = defineProps<{
  instance: null | {
    expire_at?: string;
    id: number;
    instance_no?: string;
    name?: string;
    product_name?: string;
  };
}>();
const emit = defineEmits<{ done: [Transfer] }>();
const open = defineModel<boolean>({ default: false });

const checking = ref(false);
const reasons = ref<TransferReason[]>([]);
/** 预检接口本身没通（网络问题等）：不拦着，提交时后端还会再查一遍 */
const checkFailed = ref(false);
/** 过户时这台机器会重启、内网 IP 可能变：发起前先说清楚 */
const mayRestart = ref(false);
const busy = ref(false);
const error = ref('');
const done = ref<null | Transfer>(null);
const form = reactive({ remark: '', target: '' });

const blocked = computed(() => reasons.value.length > 0);
const name = computed(
  () =>
    props.instance?.name ||
    props.instance?.instance_no ||
    `#${props.instance?.id}`,
);

watch(open, async (v) => {
  if (!v || !props.instance) return;
  Object.assign(form, { remark: '', target: '' });
  error.value = '';
  done.value = null;
  reasons.value = [];
  checkFailed.value = false;
  mayRestart.value = false;
  checking.value = true;
  try {
    const d = await checkTransfer(props.instance.id);
    reasons.value = d.transferable ? [] : d.reasons;
    mayRestart.value = d.mayRestart;
    // 说不能过户却没给原因：给一句兜底的，别让人对着空白发愣
    if (!d.transferable && d.reasons.length === 0)
      reasons.value = [{ code: 0, message: t('这台实例现在不能过户') }];
  } catch (error_) {
    const message = (error_ as Error)?.message;
    if (message) reasons.value = [{ code: 0, message }];
    else checkFailed.value = true;
  } finally {
    checking.value = false;
  }
});

// 用它的页面（实例详情、实例列表）开着页签缓存：弹窗挂在 body 上，页面被切到后台时收起来
onDeactivated(() => {
  open.value = false;
});

async function submit() {
  if (!props.instance || busy.value) return;
  const target = form.target.trim();
  if (!target) {
    error.value = t('请填写对方的账号、手机或邮箱');
    return;
  }
  busy.value = true;
  error.value = '';
  try {
    const t = await createTransfer({
      remark: form.remark.trim() || undefined,
      service_instance_id: props.instance.id,
      target,
    });
    done.value = t;
    mayRestart.value = Boolean(t.may_restart);
    emit('done', t);
  } catch (error_) {
    const list = reasonsOf(error_);
    if (list.length > 0) reasons.value = list;
    else error.value = (error_ as Error)?.message || t('过户失败，请稍后再试');
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <ElDialog v-model="open" append-to-body :title="t('实例过户')" width="520px">
    <div v-if="instance" class="tf">
      <div class="tf-inst">
        <img :src="iconUrl('icons-feature-2')" alt="" />
        <div>
          <b>{{ name }}</b>
          <div class="sc-muted sc-small">
            {{ instance.product_name
            }}<template v-if="instance.expire_at">
              ·
              {{
                t('{date} 到期', { date: fmtDate(instance.expire_at) })
              }}</template
            >
          </div>
        </div>
      </div>

      <p
        v-if="mayRestart && !checking && !blocked"
        class="sc-alert sc-alert--warn tf-restart"
        role="note"
      >
        {{
          t(
            '过户时这台机器会关机重启一次，内网 IP 可能会变。请先保存好数据，和对方约好时间。',
          )
        }}
      </p>

      <!-- 已发起 -->
      <template v-if="done">
        <div class="tf-ok">
          <b>{{ t('已发起过户') }}</b>
          <p>
            {{ t('单号') }}
            <span class="sc-mono">{{ done.transfer_no }}</span
            >{{
              t('。对方在 {time} 前接受才生效，到时没处理会自动失效。', {
                time: fmtDate(done.deadline, true),
              })
            }}
          </p>
          <p>
            {{ t('对方处理之前，你可以在「账号中心 › 实例过户」里撤回。') }}
          </p>
        </div>
        <div class="fm-foot">
          <button class="sc-btn" type="button" @click="open = false">
            {{ t('关闭') }}
          </button>
          <RouterLink
            class="sc-btn sc-btn--pri"
            to="/account/transfers?tab=outgoing"
            @click="open = false"
          >
            {{ t('查看过户记录') }}
          </RouterLink>
        </div>
      </template>

      <div v-else-if="checking" v-loading="true" class="tf-wait"></div>

      <!-- 不能过户 -->
      <template v-else-if="blocked">
        <div class="tf-block">
          <b>{{ t('这台实例现在不能过户') }}</b>
          <ul>
            <li v-for="(r, i) in reasons" :key="i">{{ r.message }}</li>
          </ul>
        </div>
        <div class="fm-foot">
          <button class="sc-btn" type="button" @click="open = false">
            {{ t('知道了') }}
          </button>
        </div>
      </template>

      <form v-else @submit.prevent="submit">
        <ul class="tf-notes">
          <li>
            {{ t('对方接受后，实例连同附加 IP、自动续费设置一起转给对方。') }}
          </li>
          <li>{{ t('只含这台实例、还没付过款的待支付账单会作废。') }}</li>
          <li>
            {{ t('对方 72 小时内没处理会自动失效；处理之前你可以撤回。') }}
          </li>
        </ul>
        <div class="fm-row tf-row">
          <label for="tf-target">{{ t('转给谁') }}</label>
          <div>
            <input
              id="tf-target"
              v-model="form.target"
              autocomplete="off"
              class="fm-input"
              maxlength="100"
              :placeholder="t('对方的登录账号、手机号或邮箱')"
            />
            <p v-if="error" class="fm-err">{{ error }}</p>
            <p v-else class="fm-hint">
              {{
                t(
                  '对方要先在本站注册。填错了不会转到别人名下：对方不接受就不生效。',
                )
              }}
            </p>
          </div>
        </div>
        <div class="fm-row tf-row">
          <label for="tf-remark">{{ t('留言') }}</label>
          <div>
            <textarea
              id="tf-remark"
              v-model="form.remark"
              class="fm-input"
              maxlength="200"
              :placeholder="t('选填，对方看得到')"
              rows="2"
            ></textarea>
          </div>
        </div>
        <p v-if="checkFailed" class="fm-hint">
          {{ t('没能提前检查这台实例能不能过户，提交时会再检查一次。') }}
        </p>
        <div class="fm-foot">
          <button class="sc-btn" type="button" @click="open = false">
            {{ t('取消') }}
          </button>
          <button class="sc-btn sc-btn--pri" :disabled="busy" type="submit">
            {{ t('发起过户') }}
          </button>
        </div>
      </form>
    </div>
  </ElDialog>
</template>

<style scoped>
.tf {
  font-size: 14px;
}

.tf-inst {
  display: flex;
  gap: 12px;
  align-items: center;
  padding: 10px 12px;
  margin-bottom: 14px;
  border: 1px solid var(--sc-split);
  border-radius: var(--sc-radius);
}

.tf-inst img {
  width: 40px;
  height: 40px;
  object-fit: contain;
}

.tf-inst > div {
  min-width: 0;
  overflow-wrap: anywhere;
}

.tf-inst b {
  font-weight: 600;
}

.tf-restart {
  margin-bottom: 14px;
}

.tf-wait {
  min-height: 120px;
}

.tf-notes {
  padding-left: 18px;
  margin-bottom: 16px;
  font-size: 13px;
  line-height: 1.8;
  color: hsl(var(--muted-foreground));
  list-style: disc;
}

.tf-row {
  grid-template-columns: 64px minmax(0, 1fr);
}

/* 英文标签比中文长（Transfer to） */
:global(html[lang^='en'] .tf-row) {
  grid-template-columns: 96px minmax(0, 1fr);
}

/* 不能过户的原因、已发起：Ant Design 的提示条（橙 / 绿，带边框） */
.tf-block {
  padding: 12px 14px;
  color: var(--sc-text);
  background: #fffbe6;
  border: 1px solid #ffe58f;
  border-radius: var(--sc-radius);
}

.tf-block b {
  font-weight: 600;
}

.tf-block ul {
  padding-left: 18px;
  margin-top: 6px;
  font-size: 13px;
  line-height: 1.8;
  list-style: disc;
}

.tf-ok {
  padding: 12px 14px;
  color: var(--sc-text);
  background: var(--sc-ok-bg);
  border: 1px solid var(--sc-ok-bd);
  border-radius: var(--sc-radius);
}

.tf-ok b {
  font-weight: 600;
}

.tf-ok p {
  margin-top: 4px;
  font-size: 13px;
}

@media (width <= 640px) {
  .tf-row,
  :global(html[lang^='en'] .tf-row) {
    grid-template-columns: 1fr;
  }
}
</style>
