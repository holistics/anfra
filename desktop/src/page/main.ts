import { createApp } from 'vue';
import '@holistics/anfra-design/fonts.css';
import '@holistics/anfra-design/tokens.css';
import '@holistics/anfra-design/type.css';
import './page.css';
import App from './App.vue';
import PalettePage from './PalettePage.vue';

const isPalette = new URLSearchParams(window.location.search).get('view') === 'palette';
if (isPalette) document.body.classList.add('bg-transparent'); // the window shows through it
createApp(isPalette ? PalettePage : App).mount('#app');
