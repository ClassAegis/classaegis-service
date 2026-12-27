<!-- SPDX-License-Identifier: AGPL-3.0-only -->
<script setup>
defineProps({ name: String })
const paths = {
 shield:'M12 3 4 6v6c0 5 8 9 8 9s8-4 8-9V6ZM8 12l3 3 5-6',
 folder:'M3 7h7l2 2h9v11H3ZM3 7V4h7l2 3',
 disk:'M4 4h16v16H4ZM8 4v6h8V4M8 20v-6h8v6',
 monitor:'M3 4h18v13H3ZM8 21h8M12 17v4',
 network:'M9 3h6v5H9ZM2 16h6v5H2ZM16 16h6v5h-6M12 8v4M5 16v-4h14v4',
 chip:'M6 6h12v12H6ZM9 9h6v6H9M9 2v4M15 2v4M9 18v4M15 18v4M2 9h4M2 15h4M18 9h4M18 15h4',
 bell:'M5 17h14l-2-3V9a5 5 0 0 0-10 0v5ZM10 21h4',
 bin:'M4 6h16M9 6V3h6v3M6 6l1 15h10l1-15M10 10v7M14 10v7',
 check:'M5 12l4 4L19 6',
 power:'M12 2v10M6 5a9 9 0 1 0 12 0',
 history:'M3 11a9 9 0 1 1 1 6M3 3v8h8M12 7v6l4 2',
 file:'M6 3h8l4 4v14H6ZM14 3v5h4M9 12h6M9 16h6',
 lock:'M5 10h14v11H5ZM8 10V7a4 4 0 0 1 8 0v3M12 14v3',
 wave:'M2 12h3l3-7 4 14 4-14 3 7h3',
 camera:'M3 6h12v12H3ZM15 10l6-4v12l-6-4',
 audio:'M3 9h4l5-5v16l-5-5H3ZM16 8a6 6 0 0 1 0 8M19 5a10 10 0 0 1 0 14',
 search:'M15 15l6 6M17 10a7 7 0 1 1-14 0 7 7 0 0 1 14 0',
}
</script>
<template><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path :d="paths[name] || paths.file" /></svg></template>
