import { createApp } from 'vue'
import { createRouter, createWebHistory } from 'vue-router'
import App from './App.vue'
import HomeView from './views/HomeView.vue'
import './style.css'

const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: '/', name: 'home', component: HomeView },
    { path: '/post/:slug', name: 'post', component: () => import('./views/PostView.vue') },
    { path: '/ask', name: 'ask', component: () => import('./views/AskView.vue') },
    { path: '/editor/:slug?', name: 'editor', component: () => import('./views/EditorView.vue') },
    { path: '/about', name: 'about', component: () => import('./views/AboutView.vue') },
    { path: '/:pathMatch(.*)*', redirect: '/' },
  ],
  scrollBehavior(to, from, saved) {
    if (saved) return saved
    if (to.hash === '#posts' || to.hash === '#about') return { el: to.hash }
    if (to.path === from.path && to.query.q === from.query.q) return false
    return { top: 0 }
  },
})

createApp(App).use(router).mount('#app')
