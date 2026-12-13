<script lang="ts" setup>
import type { Contact, ContactInput } from '#/api/domain';

import { computed, onMounted, reactive, ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { ElMessage } from 'element-plus';

import { createContact, getContact, updateContact } from '#/api/domain';
import { t } from '#/console/i18n';
import { iconUrl } from '#/console/lines';

import { contactStatus, dt } from './parts/shared';

import './parts/domain.css';

/**
 * 新建 / 修改信息模板（域名持有人的资料）。
 * 提交过实名的模板，持有人类型、名称和证件号不能再改（后端会拒绝），这几项置灰；
 * 联系方式和地址随时可以改。证件号只在这里填一次用来生成掩码，平台不存完整号码，
 * 提交实名时要再填。
 *
 * 页签缓存没开：保存后会跳回模板列表，这一页要是缓存着，下次点「新建」看到的是上次填过的表单。
 */
const route = useRoute();
const router = useRouter();
const id = computed(() =>
  route.params.id === 'new' ? 0 : Number(route.params.id),
);

const loading = ref(false);
const missing = ref(false);
const saving = ref(false);
const current = ref<Contact | null>(null);
const locked = computed(() => current.value?.locked === true);
const error = ref('');

const form = reactive({
  address: '',
  address_en: '',
  alias: '',
  city: '',
  contact: '',
  contact_en: '',
  country: 'CN',
  email: '',
  id_number: '',
  owner: '',
  owner_en: '',
  phone: '',
  province: '',
  type: 'personal' as 'enterprise' | 'personal',
  zip: '',
});

const enterprise = computed(() => form.type === 'enterprise');

async function load() {
  if (!id.value) return;
  loading.value = true;
  try {
    const c = await getContact(id.value);
    current.value = c;
    Object.assign(form, {
      address: c.address ?? '',
      address_en: c.address_en ?? '',
      alias: c.alias ?? '',
      city: c.city ?? '',
      contact: c.contact ?? '',
      contact_en: c.contact_en ?? '',
      country: c.country || 'CN',
      email: c.email ?? '',
      id_number: '',
      owner: c.owner ?? '',
      owner_en: c.owner_en ?? '',
      phone: c.phone ?? '',
      province: c.province ?? '',
      type: c.type,
      zip: c.zip ?? '',
    });
  } catch {
    missing.value = true;
  } finally {
    loading.value = false;
  }
}

/** 先查必填和最容易填错的；更细的规则以后端为准，后端的提示会直接显示 */
function check() {
  if (!form.owner.trim())
    return enterprise.value ? t('请填写企业名称') : t('请填写持有人姓名');
  if (enterprise.value && !form.contact.trim())
    return t('企业模板请填写联系人');
  if (!/^[a-z]{2}$/i.test(form.country.trim()))
    return t('国家请填两位代码，如 CN');
  if (!form.province.trim() || !form.city.trim() || !form.address.trim())
    return t('请填写省、市和详细地址');
  if (!/^\+?\d[\d .-]{5,30}$/.test(form.phone.trim()))
    return t('电话格式不对，写成 13800000000 或 +86.13800000000');
  if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(form.email.trim()))
    return t('邮箱格式不对');
  return '';
}

async function save() {
  error.value = check();
  if (error.value) return;
  const body: ContactInput = {
    address: form.address.trim(),
    address_en: form.address_en.trim(),
    alias: form.alias.trim(),
    city: form.city.trim(),
    contact: form.contact.trim(),
    contact_en: form.contact_en.trim(),
    country: form.country.trim().toUpperCase(),
    email: form.email.trim(),
    owner: form.owner.trim(),
    owner_en: form.owner_en.trim(),
    phone: form.phone.trim(),
    province: form.province.trim(),
    type: form.type,
    zip: form.zip.trim(),
    // 证件类型按持有人类型定（个人身份证、企业营业执照）；修改时沿用原来的
    ...(current.value?.id_type ? { id_type: current.value.id_type } : {}),
    ...(form.id_number.trim() ? { id_number: form.id_number.trim() } : {}),
  };
  saving.value = true;
  try {
    await (id.value ? updateContact(id.value, body) : createContact(body));
    ElMessage.success(
      id.value ? t('信息模板已保存') : t('信息模板已建好，接着提交实名'),
    );
    router.push('/domain/contacts');
  } catch {
    /* 哪一项不合格已由请求层提示 */
  } finally {
    saving.value = false;
  }
}

onMounted(load);
</script>

<template>
  <div v-loading="loading" class="pg">
    <nav class="ce-crumb">
      <RouterLink to="/domain/contacts">{{ t('信息模板') }}</RouterLink>
      / {{ id ? current?.owner || t('修改') : t('新建') }}
    </nav>

    <section v-if="missing" class="sc-card pg-empty">
      <p>{{ t('没有找到这个信息模板') }}</p>
      <RouterLink class="sc-btn" to="/domain/contacts">{{
        t('回到信息模板')
      }}</RouterLink>
    </section>

    <div v-else class="ce-two">
      <form class="ce-form" @submit.prevent="save">
        <section class="sc-card pg-sec">
          <h2>{{ t('持有人') }}</h2>
          <div class="pad">
            <p v-if="locked" class="dm-note dm-note--info ce-note">
              {{
                t(
                  '这个模板提交过实名，持有人类型、名称和证件号不能再改。要换持有人请新建一个模板。',
                )
              }}
            </p>
            <div class="fm-row">
              <span class="fm-label">{{ t('类型') }}</span>
              <div class="fm-seg">
                <button
                  :class="{ on: form.type === 'personal' }"
                  :disabled="locked"
                  type="button"
                  @click="form.type = 'personal'"
                >
                  {{ t('个人') }}
                </button>
                <button
                  :class="{ on: form.type === 'enterprise' }"
                  :disabled="locked"
                  type="button"
                  @click="form.type = 'enterprise'"
                >
                  {{ t('企业') }}
                </button>
              </div>
            </div>
            <div class="fm-row">
              <label for="ce-owner">
                {{ enterprise ? t('企业名称') : t('姓名') }}
              </label>
              <div>
                <input
                  id="ce-owner"
                  v-model="form.owner"
                  class="fm-input"
                  :disabled="locked"
                  maxlength="64"
                  :placeholder="
                    enterprise ? t('和营业执照上的一致') : t('和证件上的一致')
                  "
                />
              </div>
            </div>
            <div class="fm-row">
              <label for="ce-id">
                {{ enterprise ? t('统一社会信用代码') : t('身份证号') }}
              </label>
              <div>
                <input
                  id="ce-id"
                  v-model="form.id_number"
                  autocomplete="off"
                  class="fm-input"
                  :disabled="locked"
                  maxlength="64"
                  :placeholder="
                    current?.id_number_masked
                      ? t('已填 {no}，不改就留空', {
                          no: current.id_number_masked,
                        })
                      : t('选填，提交实名时还要再填一次')
                  "
                  spellcheck="false"
                />
                <p class="fm-hint">
                  {{ t('平台只保存打了星号的号码，用来在提交实名时核对。') }}
                </p>
              </div>
            </div>
            <div class="fm-row">
              <label for="ce-owner-en">{{ t('英文名称') }}</label>
              <div>
                <input
                  id="ce-owner-en"
                  v-model="form.owner_en"
                  class="fm-input"
                  maxlength="64"
                  :placeholder="
                    enterprise ? 'Example Tech Co., Ltd.' : 'Zhang San'
                  "
                />
                <p class="fm-hint">
                  {{ t('选填。有的后缀的注册信息要英文资料。') }}
                </p>
              </div>
            </div>
            <div class="fm-row">
              <label for="ce-alias">{{ dt('备注名') }}</label>
              <div>
                <input
                  id="ce-alias"
                  v-model="form.alias"
                  class="fm-input"
                  maxlength="64"
                  :placeholder="t('选填，只给自己看，如 公司主体')"
                />
              </div>
            </div>
          </div>
        </section>

        <section class="sc-card pg-sec">
          <h2>{{ t('联系方式') }}</h2>
          <div class="pad">
            <div class="fm-row">
              <label for="ce-contact">{{ t('联系人') }}</label>
              <div>
                <input
                  id="ce-contact"
                  v-model="form.contact"
                  class="fm-input"
                  maxlength="64"
                  :placeholder="
                    enterprise ? t('必填') : t('不填就是持有人本人')
                  "
                />
              </div>
            </div>
            <div class="fm-row">
              <label for="ce-contact-en">{{ t('联系人英文名') }}</label>
              <input
                id="ce-contact-en"
                v-model="form.contact_en"
                class="fm-input"
                maxlength="64"
                :placeholder="t('选填，如 Li Si')"
              />
            </div>
            <div class="fm-row">
              <label for="ce-phone">{{ t('电话') }}</label>
              <div>
                <input
                  id="ce-phone"
                  v-model="form.phone"
                  class="fm-input"
                  inputmode="tel"
                  placeholder="13800000000"
                />
                <p class="fm-hint">{{ t('固定电话写成 +86.02100000000。') }}</p>
              </div>
            </div>
            <div class="fm-row">
              <label for="ce-email">{{ t('邮箱') }}</label>
              <div>
                <input
                  id="ce-email"
                  v-model="form.email"
                  class="fm-input"
                  inputmode="email"
                  placeholder="owner@example.com"
                />
                <p class="fm-hint">{{ t('会登记为域名持有人的联系邮箱。') }}</p>
              </div>
            </div>
          </div>
        </section>

        <section class="sc-card pg-sec">
          <h2>{{ t('地址') }}</h2>
          <div class="pad">
            <div class="fm-row">
              <label for="ce-country">{{ t('国家或地区') }}</label>
              <div>
                <input
                  id="ce-country"
                  v-model="form.country"
                  class="fm-input ce-short"
                  maxlength="2"
                  placeholder="CN"
                />
                <p class="fm-hint">{{ t('两位代码，中国大陆是 CN。') }}</p>
              </div>
            </div>
            <div class="fm-row">
              <label for="ce-province">{{ t('省、市') }}</label>
              <div class="ce-pair">
                <input
                  id="ce-province"
                  v-model="form.province"
                  :aria-label="t('省')"
                  class="fm-input"
                  maxlength="64"
                  :placeholder="t('省，如 上海')"
                />
                <input
                  v-model="form.city"
                  :aria-label="t('市')"
                  class="fm-input"
                  maxlength="64"
                  :placeholder="t('市，如 上海')"
                />
              </div>
            </div>
            <div class="fm-row">
              <label for="ce-address">{{ t('详细地址') }}</label>
              <input
                id="ce-address"
                v-model="form.address"
                class="fm-input"
                maxlength="120"
                :placeholder="t('街道、门牌号')"
              />
            </div>
            <div class="fm-row">
              <label for="ce-address-en">{{ t('英文地址') }}</label>
              <input
                id="ce-address-en"
                v-model="form.address_en"
                class="fm-input"
                maxlength="200"
                :placeholder="t('选填，如 No.8 Example Ave')"
              />
            </div>
            <div class="fm-row">
              <label for="ce-zip">{{ t('邮编') }}</label>
              <input
                id="ce-zip"
                v-model="form.zip"
                class="fm-input ce-short"
                maxlength="16"
                :placeholder="t('选填')"
              />
            </div>
          </div>
        </section>

        <p v-if="error" class="dm-note dm-note--bad">{{ error }}</p>
        <div class="ce-foot">
          <RouterLink class="sc-btn" to="/domain/contacts">{{
            t('取消')
          }}</RouterLink>
          <button class="sc-btn sc-btn--pri" :disabled="saving" type="submit">
            {{ saving ? t('保存中') : t('保存') }}
          </button>
        </div>
      </form>

      <aside class="ce-side">
        <section class="sc-card ce-tip">
          <img alt="" :src="iconUrl('icons-feature-6')" />
          <h3>{{ t('怎么用') }}</h3>
          <ol>
            <li>{{ t('填好资料保存') }}</li>
            <li>{{ t('在模板列表里向注册商提交实名') }}</li>
            <li>{{ t('审核通过后，结算域名时选它当持有人') }}</li>
          </ol>
          <p class="sc-muted sc-small">
            {{
              t(
                '个人传身份证正反面，企业传营业执照，具体要哪几张看注册商。照片只转交注册商，平台不保存。',
              )
            }}
          </p>
        </section>
        <section v-if="current?.registrars?.length" class="sc-card ce-regs">
          <h3>{{ t('实名状态') }}</h3>
          <div v-for="r in current.registrars" :key="r.registrar" class="dm-kv">
            <span>{{ r.registrar_title || r.registrar }}</span>
            <span
              class="sc-tag"
              :class="`sc-tag--${contactStatus(r.status).kind}`"
            >
              {{ t(contactStatus(r.status).text) }}
            </span>
          </div>
        </section>
      </aside>
    </div>
  </div>
</template>

<style scoped>
.ce-crumb {
  margin-bottom: 12px;
  font-size: 14px;
  color: hsl(var(--muted-foreground));
}

.ce-crumb a:hover {
  color: hsl(var(--primary));
}

.ce-two {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 320px;
  gap: 16px;
  align-items: start;
}

.ce-form .fm-row {
  grid-template-columns: 130px minmax(0, 460px);
}

.ce-note {
  margin-bottom: 14px;
}

.ce-short {
  max-width: 140px;
}

.ce-pair {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 8px;
}

.ce-foot {
  display: flex;
  gap: 8px;
  margin-top: 12px;
}

.ce-side {
  position: sticky;
  top: 12px;
  display: grid;
  gap: 16px;
}

.ce-tip {
  padding: 16px;
}

.ce-tip img {
  width: 72px;
  height: 72px;
  margin-bottom: 6px;
  object-fit: contain;
}

.ce-tip h3,
.ce-regs h3 {
  font-size: 16px;
  font-weight: 600;
}

.ce-tip ol {
  padding-left: 18px;
  margin: 6px 0 10px;
  font-size: 13px;
  list-style: decimal;
}

.ce-regs {
  padding: 14px 16px 8px;
}

.ce-regs h3 {
  margin-bottom: 4px;
}

@media (width <= 980px) {
  .ce-two {
    grid-template-columns: minmax(0, 1fr);
  }

  .ce-side {
    position: static;
  }
}

/* 英文标签比中文长（Unified social credit code） */
:global(html[lang^='en'] .ce-form .fm-row) {
  grid-template-columns: 170px minmax(0, 460px);
}

@media (width <= 640px) {
  .ce-form .fm-row,
  :global(html[lang^='en'] .ce-form .fm-row) {
    grid-template-columns: 1fr;
  }

  .ce-foot {
    flex-wrap: wrap;
  }
}
</style>
