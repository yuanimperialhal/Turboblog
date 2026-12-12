<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { EditorState, EditorSelection } from '@codemirror/state'
import { EditorView, lineNumbers, keymap, placeholder } from '@codemirror/view'
import { defaultKeymap, history, historyKeymap, redo, redoDepth, undo, undoDepth } from '@codemirror/commands'
import { markdown } from '@codemirror/lang-markdown'
import { HighlightStyle, syntaxHighlighting } from '@codemirror/language'
import { tags } from '@lezer/highlight'
import {
  Bold, ChevronDown, CodeXml, Columns2, Eye, Heading, ImageUp, Italic, Link2, List,
  ListOrdered, Maximize2, Minimize2, Quote, Redo2, Undo2,
} from 'lucide-vue-next'
import { renderMarkdown } from '../markdown'
import { request } from '../api'

const content = defineModel<string>({ required: true })
const fullscreen = defineModel<boolean>('fullscreen', { required: true })
const emit = defineEmits<{ error: [e: unknown]; uploading: [value: boolean] }>()
const root = ref<HTMLElement>()
const preview = ref<HTMLElement>()
const file = ref<HTMLInputElement>()
const links = ref<HTMLDialogElement>()
const imageLink = ref(false)
const address = ref('')
const text = ref('')
const uploading = ref(false)
const line = ref(1)
const synced = ref(true)
const canUndo = ref(false)
const canRedo = ref(false)
const mode = ref(window.innerWidth < 760 ? 'edit' : 'split')
const html = computed(() => renderMarkdown(content.value))
let editor: EditorView
let scrolling: HTMLElement | null = null

function sync(from: HTMLElement, to?: HTMLElement) {
  if (!to || !synced.value || mode.value !== 'split') return
  if (scrolling === from) {
    scrolling = null
    return
  }
  const range = from.scrollHeight - from.clientHeight
  if (range <= 0) return
  const offset = Math.round(from.scrollTop / range * (to.scrollHeight - to.clientHeight))
  if (Math.abs(offset - to.scrollTop) > 1) {
    scrolling = to
    to.scrollTop = offset
  }
}

onMounted(() => {
  editor = new EditorView({
    parent: root.value,
    state: EditorState.create({
      doc: content.value,
      extensions: [
        lineNumbers(), history(), markdown(), EditorView.lineWrapping,
        placeholder('从这里开始写作…'),
        EditorView.contentAttributes.of({ 'aria-label': '正文 Markdown' }),
        keymap.of([...historyKeymap, ...defaultKeymap]),
        syntaxHighlighting(HighlightStyle.define([
          { tag: tags.heading, class: 'md-heading' },
          { tag: [tags.quote, tags.link, tags.processingInstruction], class: 'md-highlight' },
          { tag: tags.url, class: 'md-url' },
          { tag: tags.strong, fontWeight: 'bold' },
          { tag: tags.emphasis, fontStyle: 'italic' },
        ])),
        EditorView.updateListener.of(({ state, docChanged }) => {
          if (docChanged) content.value = state.doc.toString()
          line.value = state.doc.lineAt(state.selection.main.head).number
          canUndo.value = undoDepth(state) > 0
          canRedo.value = redoDepth(state) > 0
        }),
        EditorView.domEventHandlers({ scroll: (_, view) => sync(view.scrollDOM, preview.value) }),
      ],
    }),
  })
})

watch(mode, () => editor.requestMeasure(), { flush: 'post' })
watch(content, value => {
  // The server can normalize surrounding whitespace on an explicit save.
  if (editor.state.doc.toString() !== value) {
    editor.dispatch({ changes: { from: 0, to: editor.state.doc.length, insert: value } })
  }
})
onBeforeUnmount(() => editor.destroy())

function insert(body: string, before = '', after = '', block = false) {
  const { from, to } = editor.state.selection.main
  const doc = editor.state.doc
  if (block && doc.lineAt(from).from < from) before = '\n' + before
  if (block && doc.lineAt(to).to > to) after += '\n'
  const start = from + before.length
  editor.dispatch({
    changes: { from, to, insert: before + body + after },
    selection: EditorSelection.range(start, start + body.length),
    scrollIntoView: true,
    userEvent: 'input',
  })
  editor.focus()
}

function selected() {
  return editor.state.sliceDoc(editor.state.selection.main.from, editor.state.selection.main.to)
}

function prefix(marker: string, fallback: string) {
  const lines = (selected() || fallback).split('\n')
  insert(lines.map((s, i) => (marker || (i + 1) + '. ') + s).join('\n'), '', '', true)
}

function addLink() {
  text.value = selected()
  address.value = ''
  links.value?.showModal()
}

function commitLink() {
  const url = address.value.trim()
  if (!url) return
  links.value?.close()
  insert(text.value || (imageLink.value ? '图片' : '链接'), imageLink.value ? '![' : '[', '](<' + url.replace(/>/g, '%3E') + '>)')
}

const fence = '```'
const tools = [
  { icon: Heading, label: '标题', run: () => prefix('## ', '小标题') },
  { icon: Bold, label: '加粗', run: () => insert(selected() || '加粗文字', '**', '**') },
  { icon: Italic, label: '斜体', run: () => insert(selected() || '斜体文字', '*', '*') },
  { icon: Quote, label: '引用', run: () => prefix('> ', '引用内容') },
  { icon: CodeXml, label: '代码块', run: () => insert(selected() || '代码', fence + '\n', '\n' + fence, true) },
  { icon: List, label: '无序列表', run: () => prefix('- ', '列表项') },
  { icon: ListOrdered, label: '有序列表', run: () => prefix('', '列表项') },
  { icon: Link2, label: '插入链接或图片', run: addLink },
]

async function upload() {
  const image = file.value?.files?.[0]
  if (!image || !file.value) return
  file.value.value = ''
  uploading.value = true
  emit('uploading', true)
  try {
    const data = await new Promise<string>((resolve, reject) => {
      const reader = new FileReader()
      reader.onload = () => resolve(String(reader.result))
      reader.onerror = () => reject(new Error('无法读取图片。'))
      reader.readAsDataURL(image)
    })
    const result = await request<{ image: { url: string } }>('/api/uploads', {
      method: 'POST', body: JSON.stringify({ name: image.name, type: image.type, data }),
    })
    const alt = image.name.replace(/\.[^.]*$/, '').replace(/[[\]\\\r\n]/g, '') || '图片'
    const { doc, selection } = editor.state
    const at = selection.main.empty ? selection.main.head : doc.lineAt(selection.main.to).to
    const value = '\n![' + alt + '](' + result.image.url + ')\n'
    editor.dispatch({
      changes: { from: at, insert: value }, selection: { anchor: at + value.length },
      scrollIntoView: true, userEvent: 'input',
    })
    editor.focus()
  } catch (e) {
    emit('error', e)
  } finally {
    uploading.value = false
    emit('uploading', false)
  }
}
</script>

<template>
  <div class="toolbox">
    <div class="tools" :inert="uploading || mode === 'preview'">
      <button title="撤销" aria-label="撤销" :disabled="!canUndo" @click="undo(editor)"><Undo2 /></button>
      <button title="重做" aria-label="重做" :disabled="!canRedo" @click="redo(editor)"><Redo2 /></button>
      <i />
      <template v-for="tool in tools" :key="tool.label">
        <i v-if="tool.icon === List" />
        <button :title="tool.label" :aria-label="tool.label" @click="tool.run"><component :is="tool.icon" /></button>
      </template>
      <button aria-label="上传图片" title="上传图片" @click="file?.click()"><ImageUp /><span>{{ uploading ? '正在上传…' : '上传图片' }}</span></button>
      <input ref="file" type="file" accept="image/png,image/jpeg,image/webp,image/gif" hidden @change="upload" />
    </div>
    <label class="mode">
      <Columns2 />
      <select v-model="mode" aria-label="预览方式">
        <option value="split">分栏预览</option>
        <option value="edit">仅编辑</option>
        <option value="preview">仅预览</option>
      </select>
      <ChevronDown />
    </label>
    <i />
    <button :aria-label="fullscreen ? '退出全屏' : '全屏'" :title="fullscreen ? '退出全屏' : '全屏'" @click="fullscreen = !fullscreen">
      <Minimize2 v-if="fullscreen" /><Maximize2 v-else />
    </button>
  </div>
  <div class="panes" :class="mode">
    <section v-show="mode !== 'preview'" :inert="uploading">
      <div class="caption"><CodeXml :size="18" />Markdown</div>
      <div ref="root" class="source" />
    </section>
    <section v-show="mode !== 'edit'">
      <div class="caption"><Eye :size="18" />实时预览</div>
      <article ref="preview" class="markdown-body" @scroll="sync(preview!, editor.scrollDOM)" v-html="html" />
    </section>
  </div>
  <div class="foot">
    第 {{ line }} 行 <i /> Markdown
    <button role="switch" :aria-checked="synced" @click="synced = !synced"><Link2 :size="16" />同步滚动 <b /></button>
  </div>
  <dialog ref="links" aria-label="插入链接或图片">
    <form @submit.prevent="commitLink">
      <h2>插入链接或图片</h2>
      <label>文字描述<input v-model="text" placeholder="链接文字或图片说明" /></label>
      <label>地址<input v-model="address" required placeholder="https://" /></label>
      <label><input v-model="imageLink" type="checkbox" /> 插入为图片</label>
      <div class="actions">
        <button type="button" @click="links?.close()">取消</button>
        <button type="submit" class="primary">插入</button>
      </div>
    </form>
  </dialog>
</template>

<style scoped>
.toolbox, .tools, .mode, .caption, .foot { display: flex; align-items: center; }
.toolbox {
  padding: 0 26px; height: 57px; border-block: 1px solid var(--line);
  background: color-mix(in srgb, var(--surface), var(--wash) 25%);
  color: var(--body-ink); gap: 19px; flex: none;
}
.tools { overflow-x: auto; gap: 12px; scrollbar-width: thin; }
.tools[inert] { opacity: .55; }
.toolbox button { flex: none; padding: 6px; border-radius: 6px; gap: 8px; font-size: 15px; }
.toolbox button:hover:not(:disabled) { background: var(--wash); }
.toolbox :deep(svg) { width: 19px; height: 19px; }
i { width: 1px; height: 19px; background: var(--line); flex: none; }
.tools i { margin: 0 5px; }
.mode {
  margin-left: auto; background: var(--wash); border-radius: 7px;
  position: relative; color: var(--accent); flex: none;
}
.mode select {
  appearance: none; font: inherit; font-size: 15px; cursor: pointer; color: inherit;
  background: transparent; border: 0; padding: 6px 34px 6px 38px;
}
.mode option { background: var(--surface); }
.mode svg { pointer-events: none; position: absolute; left: 12px; width: 18px; }
.mode svg:last-child { left: auto; right: 12px; width: 15px; }
.panes { display: grid; grid-template-rows: minmax(0, 1fr); flex: 1; min-height: 0; }
.split { grid-template-columns: repeat(2, minmax(0, 1fr)); }
.split section + section { border-left: 1px solid var(--line); }
section { display: flex; flex-direction: column; min-width: 0; min-height: 0; }
.caption { height: 62px; gap: 8px; color: var(--muted); font-size: 15px; padding: 0 33px; flex: none; }
.source { flex: 1; min-height: 0; }
.source :deep(.cm-editor) { height: 100%; outline: none; }
.source :deep(.cm-scroller) { font: inherit; font-size: 17px; line-height: 38px; color: var(--body-ink); letter-spacing: .3px; }
.source :deep(.cm-gutters) { border: 0; background: var(--surface); color: color-mix(in srgb, var(--muted), var(--surface) 28%); }
.source :deep(.cm-lineNumbers .cm-gutterElement) { min-width: 61px; padding: 0 16px; font: 14px/38px Consolas,monospace; }
.source :deep(.cm-content) { padding: 0 20px 60px 0; caret-color: var(--accent); }
.source :deep(.md-heading) { color: var(--accent); font-weight: bold; font-size: 21px; line-height: 1; }
.source :deep(.md-highlight) { color: var(--accent); }
.source :deep(.md-url) { color: #198d7c; }
.source :deep(.cm-placeholder) { color: var(--muted); }
.markdown-body { flex: 1; overflow: auto; padding: 0 34px 60px; font-size: 17px; line-height: 1.9; color: var(--body-ink); overflow-wrap: anywhere; }
.markdown-body :deep(h2) { font-size: 26px; line-height: 1.5; margin: 20px 0 12px; color: var(--text); }
.markdown-body :deep(> :first-child) { margin-top: 2px; }
.markdown-body :deep(p) { margin: 0 0 18px; }
.markdown-body :deep(blockquote) { border-radius: 0 8px 8px 0; border-left: 3px solid #4788f9; background: var(--wash); padding: 13px 16px; color: var(--body-ink); margin: 18px 0; font-size: inherit; line-height: 1.5; }
.markdown-body :deep(blockquote p:last-child) { margin: 0; }
.markdown-body :deep(img) { max-width: 100%; display: block; height: auto; margin: 19px 0; border-radius: 10px; }
.foot { height: 49px; gap: 16px; color: var(--muted); border-top: 1px solid var(--line); padding: 0 30px; font-size: 14px; flex: none; }
.foot button { margin-left: auto; gap: 8px; }
.foot b { width: 32px; height: 18px; background: var(--muted); border-radius: 10px; display: flex; align-items: center; padding: 3px; margin-left: 8px; }
.foot b::after { content: ''; background: white; width: 12px; height: 12px; border-radius: 50%; }
.foot [aria-checked=true] b { background: #397eff; justify-content: flex-end; }
@media (max-width: 1050px) {
  .tools { gap: 4px; }
  .toolbox { gap: 8px; padding: 0 12px; }
  .tools span { display: none; }
}
@media (max-width: 759px) {
  .toolbox { flex-wrap: wrap; height: auto; padding: 6px 10px; gap: 4px; }
  .tools { width: 100%; justify-content: space-between; gap: 1px; }
  .tools button { padding: 5px 4px; }
  .tools i { display: none; }
  .mode { margin-left: 0; margin-right: auto; }
  .mode select { font-size: 14px; padding-block: 4px; }
  .split { grid-template-columns: minmax(0, 1fr); grid-template-rows: repeat(2, minmax(0, 1fr)); }
  .split section + section { border-top: 1px solid var(--line); border-left: 0; }
  .caption { padding: 0 16px; height: 38px; font-size: 13px; }
  .markdown-body { padding-inline: 16px; font-size: 16px; }
  .source :deep(.cm-lineNumbers .cm-gutterElement) { min-width: 32px; padding: 0 6px; font-size: 12px; line-height: 30px; }
  .source :deep(.cm-scroller) { font-size: 16px; line-height: 30px; }
  .source :deep(.cm-content) { padding-right: 10px; }
  .foot { gap: 8px; font-size: 12px; padding: 0 12px; height: 40px; }
  .foot b { margin: 0; }
}
</style>
