// First: takes the secret out of the address's fragment before the router reads it as a route
import './lib/keyBoot.ts'
import './app.css'
import { mount } from 'svelte'
import App from './App.svelte'
import { initTheme } from './lib/theme/theme.svelte.ts'
import { initAppIcon } from './lib/appIcon.svelte.ts'
import { LOOK_CSS } from './lib/theme/lookCss.ts'
import { browserSheenPage, trackSheen } from './lib/theme/sheen.ts'

// The look's rules go first in the head, so a theme's rule wins a tie
const look = document.createElement('style')
look.id = 'conn-look'
look.textContent = LOOK_CSS
document.head.prepend(look)

initTheme()
initAppIcon()
trackSheen(browserSheenPage(document, window))

mount(App, { target: document.getElementById('app')! })
