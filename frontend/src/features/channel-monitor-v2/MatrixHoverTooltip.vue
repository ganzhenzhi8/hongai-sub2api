<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref } from 'vue'

const element = ref<HTMLElement | null>(null)
const lines = ref<string[]>([])
const visible = ref(false)
const position = ref({ left: '0px', top: '0px' })
let sequence = 0

function hide() {
  sequence++
  visible.value = false
}

async function show(target: HTMLElement, content: string[]) {
  const id = ++sequence
  const anchor = target.getBoundingClientRect()
  lines.value = content
  visible.value = true
  await nextTick()
  if (id !== sequence || !element.value) return
  const { width, height } = element.value.getBoundingClientRect()
  const left = Math.max(12, Math.min(window.innerWidth - width - 12, anchor.left + anchor.width / 2 - width / 2))
  const preferredTop = anchor.top >= height + 20 ? anchor.top - height - 8 : anchor.bottom + 8
  const top = Math.max(12, Math.min(window.innerHeight - height - 12, preferredTop))
  position.value = { left: `${left}px`, top: `${top}px` }
}

onMounted(() => {
  window.addEventListener('scroll', hide, { passive: true, capture: true })
  window.addEventListener('resize', hide, { passive: true })
})
onBeforeUnmount(() => {
  sequence++
  window.removeEventListener('scroll', hide, true)
  window.removeEventListener('resize', hide)
})
defineExpose({ show, hide })
</script>

<template>
  <Teleport to="body">
    <div v-if="visible" ref="element" class="matrix-floating-tooltip" :style="position" role="tooltip">
      <span v-for="(line, index) in lines" :key="index" class="matrix-floating-tooltip-line" :class="{ 'matrix-floating-tooltip-title': index === 0 }">{{ line }}</span>
    </div>
  </Teleport>
</template>

<style scoped>
.matrix-floating-tooltip { pointer-events:none; position:fixed; z-index:9999; width:max-content; max-width:calc(100vw - 24px); padding:8px 10px; border:1px solid #e5e7eb; border-radius:8px; background:#fff; box-shadow:0 6px 18px #0002; overflow-wrap:anywhere; }
.matrix-floating-tooltip-line { display:block; font-size:11px; line-height:1.45; color:#4b5563; }
.matrix-floating-tooltip-title { margin-bottom:3px; font-weight:600; color:#111827; }
.dark .matrix-floating-tooltip { border-color:#374151; background:#111827; }
.dark .matrix-floating-tooltip-line { color:#d1d5db; }
.dark .matrix-floating-tooltip-title { color:#f3f4f6; }
</style>
