<!-- 推送日志 -->
<template>
  <notify-log-table channel="other" cache-key="LogPush" />
</template>
<script setup lang="ts">
  import NotifyLogTable from '../notify-log-table.vue';
  defineOptions({ name: 'LogPush' });
</script>
