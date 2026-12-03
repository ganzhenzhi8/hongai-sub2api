<template><section v-if="show" class="space-y-5"><slot /><div v-if="$slots.footer" class="border-t border-gray-100 pt-4 dark:border-dark-700"><slot name="footer" /></div></section></template>
<script setup lang="ts">
defineProps({ show: { type: Boolean, default: true } })
</script>
