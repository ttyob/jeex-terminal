<script setup lang="ts">
import LinkPreviewDialog from "./LinkPreviewDialog.vue";
import { closeLinkPreview, linkPreview } from "../linkPreview";
</script>

<template>
  <LinkPreviewDialog
    v-model="linkPreview.open"
    :url="linkPreview.url"
    @closed="closeLinkPreview"
  />
</template>
