import { createApp } from 'vue'
import { createPinia } from 'pinia'
import App from './App.vue'
import router from './router'
import { useTheme } from './stores/theme'
import { installUi } from './ui'
import './ui/tokens.css'
import './ui/ui.css'
import './ui/shell.css'

const app = createApp(App)
app.use(createPinia())
useTheme().apply()

installUi(app)

app.use(router).mount('#app')
