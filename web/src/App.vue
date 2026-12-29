<script setup lang="ts">
import GlobalLinkPreview from "./components/GlobalLinkPreview.vue";
</script>

<template>
  <router-view v-slot="{ Component }"><transition name="page" mode="out-in"><component :is="Component" /></transition></router-view>
  <!-- Links must never replace the application document: browser tabs can go
       back, a WebView2 window cannot. -->
  <GlobalLinkPreview />
</template>
