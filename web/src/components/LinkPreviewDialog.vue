<script setup lang="ts">
import { computed } from "vue";
import { ElMessage } from "element-plus";
import { Copy, Download, ExternalLink } from "@lucide/vue";
import QrcodeVue from "qrcode.vue";
import { openExternalLink } from "../linkPreview";

const props = withDefaults(
  defineProps<{
    modelValue: boolean;
    url?: string;
    fileName?: string;
    downloadUrl?: string;
    expiresAt?: string;
    loading?: boolean;
  }>(),
  { url: "", fileName: "", downloadUrl: "", expiresAt: "", loading: false },
);
const emit = defineEmits<{ "update:modelValue": [boolean]; closed: [] }>();

const host = computed(() => {
  try {
    return new URL(props.url).host;
  } catch {
    return "";
  }
});
const expiresText = computed(() =>
  props.expiresAt
    ? new Date(props.expiresAt).toLocaleString("zh-CN", { hour12: false })
    : "",
);

async function copyLink() {
  try {
    await navigator.clipboard.writeText(props.url);
    ElMessage.success("链接已复制");
  } catch {
    const input = document.createElement("textarea");
    input.value = props.url;
    input.style.position = "fixed";
    input.style.opacity = "0";
    document.body.appendChild(input);
    input.select();
    const copied = document.execCommand("copy");
    input.remove();
    if (copied) ElMessage.success("链接已复制");
    else ElMessage.error("浏览器禁止访问剪贴板");
  }
}

function downloadFile() {
  if (!props.downloadUrl) return;
  const link = document.createElement("a");
  link.href = props.downloadUrl;
  link.click();
}
</script>

<template>
  <el-dialog
    :model-value="modelValue"
    class="terminal-link-dialog"
    :title="fileName ? '扫码下载文件' : '扫描二维码'"
    width="min(420px, calc(100vw - 28px))"
    append-to-body
    destroy-on-close
    @update:model-value="emit('update:modelValue', $event)"
    @closed="emit('closed')"
  >
    <div class="terminal-link-preview" aria-live="polite">
      <div class="terminal-link-qr">
        <div v-if="loading" class="terminal-link-loading" role="status">
          <span class="terminal-link-loading-spinner" aria-hidden="true"></span>
          <small>正在生成临时下载链接…</small>
        </div>
        <QrcodeVue
          v-else-if="url"
          :value="url"
          :size="232"
          level="L"
          render-as="svg"
          background="#ffffff"
          foreground="#111318"
        />
      </div>
      <strong>{{ fileName || host }}</strong>
      <code v-if="url" :title="url">{{ url }}</code>
      <small v-if="fileName && expiresText">扫码后直接下载 · 有效至 {{ expiresText }}</small>
    </div>
    <template #footer>
      <el-button :icon="Copy" :disabled="!url" @click="copyLink">复制链接</el-button>
      <el-button v-if="downloadUrl" :icon="Download" @click="downloadFile">直接下载</el-button>
      <el-button :icon="ExternalLink" :disabled="!url" @click="openExternalLink(url)"
        >浏览器打开</el-button
      >
    </template>
  </el-dialog>
</template>
