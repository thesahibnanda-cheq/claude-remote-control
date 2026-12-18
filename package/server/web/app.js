import { MicController } from './mic.js'

const WORKING_DELAY = 1500
const IDLE_DELAY = 4000
const PAGE_SIZE = 60
const PICKUP_TIMEOUT = 60000
const PLAN_BLOCKS = 'h1, h2, h3, h4, p, li, pre, blockquote, .table'
const QUOTE_LENGTH = 140
const START_MESSAGE = 'Start the plan'

const $ = id => document.getElementById(id)
const sessionID = decodeURIComponent(location.pathname.slice(1))

class ApiError extends Error {
  constructor(status, code, message) {
    super(message)
    this.status = status
    this.code = code
  }
}

async function request(path, body, { contentType = 'application/json', signal } = {}) {
  const options = body === undefined ? { signal } : {
    method: 'POST',
    headers: { 'Content-Type': contentType },
    body: contentType === 'application/json' ? JSON.stringify(body) : body,
    signal,
  }
  let response
  try {
    response = await fetch(path, options)
  } catch (error) {
    if (error.name === 'AbortError') throw error
    $('offline').hidden = false
    throw new ApiError(0, 'offline', 'Can’t reach your Mac. Check that it is awake and online.')
  }
  const content = await response.json().catch(error => {
    if (error.name === 'AbortError') throw error
    return null
  })
  if (!content) {
    $('offline').hidden = false
    throw new ApiError(response.status, 'offline', 'Can’t reach your Mac. Check that it is awake and online.')
  }
  $('offline').hidden = true
  if (response.ok) return content
  const { code, message } = content.error
  if (code === 'login_required') showLogin(message)
  throw new ApiError(response.status, code, message)
}

function show(view) {
  for (const id of ['login', 'list', 'chat']) $(id).hidden = id !== view
}

function showLogin(message) {
  stopPolling()
  if (message) $('login-message').textContent = message
  show('login')
}

function element(tag, className, text) {
  const node = document.createElement(tag)
  if (className) node.className = className
  if (text !== undefined) node.textContent = text
  return node
}

function button(label, className, onClick) {
  const node = element('button', className, label)
  node.type = 'button'
  node.addEventListener('click', onClick)
  return node
}

function rich(html, className = '') {
  const node = element('div', `rich ${className}`.trim())
  node.innerHTML = html
  for (const table of node.querySelectorAll('table')) {
    const wrapper = element('div', 'table')
    table.replaceWith(wrapper)
    wrapper.append(table)
  }
  for (const link of node.querySelectorAll('a')) {
    link.target = '_blank'
    link.rel = 'noopener noreferrer'
  }
  return node
}

const STATES = { busy: 'Working', waiting: 'Needs you', idle: 'Ready' }

function shortFolder(path) {
  return path.split('/').filter(Boolean).slice(-2).join('/') || path
}

function relativeTime(value) {
  const then = new Date(value)
  const minutes = Math.round((Date.now() - then) / 60000)
  if (minutes < 1) return 'now'
  if (minutes < 60) return `${minutes} min`
  if (minutes < 60 * 24) return `${Math.round(minutes / 60)} h`
  if (minutes < 60 * 24 * 7) return `${Math.round(minutes / 1440)} d`
  return then.toLocaleDateString(undefined, { day: 'numeric', month: 'short' })
}

let sessions = []

async function showList() {
  show('list')
  $('search').addEventListener('input', renderList)
  document.addEventListener('visibilitychange', () => { if (!document.hidden) loadList() })
  $('list-body').replaceChildren(element('p', 'empty', 'Loading chats…'))
  await loadList()
}

async function loadList() {
  try {
    sessions = (await request('/api/sessions')).sessions
    renderList()
  } catch (error) {
    if (sessions.length) return
    const failed = element('div', 'empty')
    failed.append(element('p', '', error.message), button('Try again', 'quiet', loadList))
    $('list-body').replaceChildren(failed)
  }
}

function renderList() {
  const query = $('search').value.trim().toLowerCase()
  const matching = sessions.filter(s => `${s.title} ${s.directory}`.toLowerCase().includes(query))
  const groups = [['Open now', matching.filter(s => s.isLive)], ['Earlier', matching.filter(s => !s.isLive)]]
  const content = groups.filter(([, items]) => items.length).map(([title, items]) => {
    const section = element('section')
    const rows = element('ul', 'rows')
    rows.append(...items.map(sessionRow))
    section.append(element('h2', 'group-title', title), rows)
    return section
  })
  const emptyText = query ? `No chats match “${query}”.` : 'No Claude chats on this Mac yet.'
  $('list-body').replaceChildren(...(content.length ? content : [element('p', 'empty', emptyText)]))
}

function sessionRow(session) {
  const item = element('li')
  const link = element('a', 'row')
  link.href = `/${encodeURIComponent(session.id)}`
  const state = element('span', `row-state ${session.status}`, STATES[session.status] || '')
  link.append(
    element('span', 'row-title', session.title || 'Untitled chat'),
    element('span', 'row-time', relativeTime(session.time)),
    element('span', 'row-folder', shortFolder(session.directory)),
    state,
  )
  item.append(link)
  return item
}

const api = `/api/sessions/${encodeURIComponent(sessionID)}`

const mic = new MicController({
  elements: {
    button: $('mic'),
    row: $('composer-row'),
    bar: $('recording'),
    label: $('mic-label'),
    time: $('mic-time'),
    meter: $('mic-meter'),
    level: $('mic-level'),
    done: $('mic-done'),
    cancel: $('mic-cancel'),
  },
  transcribe: transcribeAudio,
  insertText: insertIntoPrompt,
  notify: text => notify(text),
  onChange: () => setComposer(chat.isOpen),
})

async function transcribeAudio(audio, signal) {
  try {
    const { text } = await request('/api/transcriptions', audio, { contentType: 'audio/wav', signal })
    return text
  } catch (error) {
    if (error.code === 'unavailable') mic.setAvailable(false)
    throw error
  }
}

function insertIntoPrompt(text) {
  const field = $('prompt')
  const before = field.value.slice(0, field.selectionStart)
  const after = field.value.slice(field.selectionEnd)
  const lead = before && !/\s$/.test(before) ? ' ' : ''
  const tail = after && !/^\s/.test(after) ? ' ' : ''
  field.value = before + lead + text + tail + after
  const caret = before.length + lead.length + text.length
  field.setSelectionRange(caret, caret)
  sessionStorage.setItem(`draft:${sessionID}`, field.value)
  resizePrompt()
}

function loadFeatures() {
  request('/api/features')
    .then(features => mic.setAvailable(features.transcribe))
    .catch(() => mic.setAvailable(false))
}
const chat = { messages: [], handledPlan: '', limit: PAGE_SIZE, isOpen: false, isSending: false, sentAfter: '', sentAt: 0, loaded: '', questionID: '', timer: 0, round: 0 }

async function showChat() {
  show('chat')
  $('chat-title').textContent = 'Chat'
  $('prompt').value = sessionStorage.getItem(`draft:${sessionID}`) || ''
  resizePrompt()
  setComposer(false)
  setStatus('Loading…')
  request('/api/sessions').then(({ sessions }) => {
    const session = sessions.find(s => s.id === sessionID)
    if (!session) return
    $('chat-title').textContent = session.title || 'Untitled chat'
    document.title = session.title || 'Claude remote'
  }).catch(() => {})
  loadFeatures()
  await loadChat(true).catch(error => { if (error.code !== 'not_found') notify(error.message) })
  await openChat(false)
}

async function loadChat(jump) {
  const scroller = $('scroller')
  const isNearEnd = scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight < 120
  const { total, messages } = await request(`${api}/chat?limit=${chat.limit}`)
  chat.messages = messages
  renderMessages()
  $('earlier').hidden = messages.length >= total
  if (jump || isNearEnd) scrollToEnd()
}

function renderMessages() {
  const pending = pendingPlanIndex(chat.messages)
  $('messages').replaceChildren(...chat.messages.map((message, index) => {
    if (message.role !== 'claude') return element('div', 'message user', message.text)
    if (index === pending) return planCard(message)
    const node = rich(message.html, 'message')
    if (message.plan) node.prepend(planTag(message, index > lastUserIndex(chat.messages)))
    return node
  }))
}

function lastUserIndex(messages) {
  return messages.map(message => message.role).lastIndexOf('user')
}

function pendingPlanIndex(messages) {
  const index = messages.map(message => Boolean(message.plan)).lastIndexOf(true)
  if (index < 0 || index < lastUserIndex(messages)) return -1
  const id = planID(messages[index])
  if (chat.handledPlan === id || localStorage.getItem(`dismissed:${sessionID}:${id}`)) return -1
  return index
}

function planID(message) {
  const html = `${message.sentAt}\n${message.html}`
  let hash = 5381
  for (let i = 0; i < html.length; i++) hash = (hash * 33 + html.charCodeAt(i)) >>> 0
  return hash.toString(36)
}

function planTag(message, canReview) {
  const tag = element('div', 'plan-tag')
  tag.append(element('span', 'plan-badge', 'Plan'))
  if (canReview) {
    tag.append(button('Review', 'link', () => {
      localStorage.removeItem(`dismissed:${sessionID}:${planID(message)}`)
      renderMessages()
    }))
  }
  return tag
}

function readComments(id) {
  try {
    return JSON.parse(sessionStorage.getItem(`comments:${sessionID}:${id}`)) || {}
  } catch {
    return {}
  }
}

function saveComments(id, comments) {
  const key = `comments:${sessionID}:${id}`
  if (Object.keys(comments).length) sessionStorage.setItem(key, JSON.stringify(comments))
  else sessionStorage.removeItem(key)
}

function planCard(message) {
  const id = planID(message)
  const comments = readComments(id)
  const card = element('section', 'plan-card')
  card.setAttribute('aria-label', 'Plan from Claude')
  const head = element('div', 'plan-head')
  head.append(element('span', 'plan-badge', 'Plan'), element('span', 'plan-hint', 'Tap any line to comment on it'))
  const body = rich(message.html, 'plan-body')
  const blocks = [...body.querySelectorAll(PLAN_BLOCKS)]
  const quotes = blocks.map(block => block.textContent.replace(/\s+/g, ' ').trim())
  const actions = element('div', 'plan-actions')

  const placeAfter = (block, node) => {
    if (block.tagName === 'LI') block.append(node)
    else block.after(node)
  }
  const showComment = index => {
    const block = blocks[index]
    block.querySelector(':scope > .comment')?.remove()
    if (block.nextElementSibling?.classList.contains('comment')) block.nextElementSibling.remove()
    block.classList.toggle('has-comment', Boolean(comments[index]))
    if (!comments[index]) return
    const bubble = button(comments[index].text, 'comment', () => openEditor(index))
    bubble.setAttribute('aria-label', `Your comment: ${comments[index].text}. Tap to edit.`)
    placeAfter(block, bubble)
  }
  const closeEditors = () => card.querySelectorAll('.comment-editor').forEach(editor => editor.remove())
  const openEditor = index => {
    closeEditors()
    const block = blocks[index]
    if (block.tagName === 'LI') block.querySelector(':scope > .comment')?.remove()
    else if (block.nextElementSibling?.classList.contains('comment')) block.nextElementSibling.remove()
    const editor = element('div', 'comment-editor')
    const field = element('textarea')
    field.rows = 2
    field.placeholder = 'Your comment on this line'
    field.value = comments[index]?.text || ''
    const finish = () => {
      const text = field.value.trim()
      if (text) comments[index] = { quote: quotes[index], text }
      else delete comments[index]
      saveComments(id, comments)
      editor.remove()
      showComment(index)
      renderActions()
    }
    field.addEventListener('input', () => {
      const text = field.value.trim()
      if (text) comments[index] = { quote: quotes[index], text }
      else delete comments[index]
      saveComments(id, comments)
      renderActions()
    })
    const row = element('div', 'comment-row')
    row.append(button('Remove', 'link', () => { field.value = ''; finish() }), button('Done', 'quiet small', finish))
    editor.append(field, row)
    placeAfter(block, editor)
    block.classList.add('has-comment')
    field.focus()
  }

  const renderActions = () => {
    const count = Object.keys(comments).length
    const disabled = isSendingBlocked(chat.isOpen)
    const start = button('Start', count ? 'quiet' : 'primary', () => answerPlan(id, START_MESSAGE))
    const dismiss = button('Dismiss', 'link', () => {
      localStorage.setItem(`dismissed:${sessionID}:${id}`, '1')
      renderMessages()
    })
    const buttons = [dismiss]
    if (count) {
      const label = count === 1 ? 'Send 1 comment' : `Send ${count} comments`
      buttons.push(start, button(label, 'primary', () => answerPlan(id, commentsMessage(comments), true)))
    } else {
      buttons.push(start)
    }
    buttons.slice(1).forEach(node => { node.disabled = disabled })
    actions.replaceChildren(...buttons)
  }

  body.addEventListener('click', event => {
    if (event.target.closest('a, .comment, .comment-editor')) return
    const block = event.target.closest(PLAN_BLOCKS)
    const index = blocks.indexOf(block)
    if (index >= 0) openEditor(index)
  })
  blocks.forEach((block, index) => {
    block.classList.add('commentable')
    showComment(index)
  })
  renderActions()
  card.append(head, body, actions)
  return card
}

function commentsMessage(comments) {
  const lines = ['Comments on the plan:']
  Object.keys(comments).map(Number).sort((a, b) => a - b).forEach((index, position) => {
    const { quote, text } = comments[index]
    const short = quote.length > QUOTE_LENGTH ? `${quote.slice(0, QUOTE_LENGTH)}…` : quote
    lines.push('', `${position + 1}. On “${short}”:`, text)
  })
  return lines.join('\n')
}

async function answerPlan(id, text, includesComments = false) {
  const extra = includesComments ? $('prompt').value.trim() : ''
  const message = extra ? `${text}\n\nAlso: ${extra}` : text
  chat.handledPlan = id
  renderMessages()
  if (extra) {
    $('prompt').value = ''
    resizePrompt()
  }
  const isSent = await send(message)
  if (isSent) {
    saveComments(id, {})
    if (extra) sessionStorage.removeItem(`draft:${sessionID}`)
    return
  }
  chat.handledPlan = ''
  if (extra && !$('prompt').value) $('prompt').value = extra
  resizePrompt()
  renderMessages()
}

function scrollToEnd() {
  $('scroller').scrollTop = $('scroller').scrollHeight
}

async function openChat(interrupt) {
  hideNotice()
  setStatus('Opening on your Mac…')
  try {
    await request(`${api}/open`, { interrupt })
  } catch (error) {
    if (error.code === 'login_required') return
    if (error.code !== 'not_ready') return openFailed(error)
  }
  chat.isOpen = true
  setComposer(true)
  poll()
}

function openFailed(error) {
  setStatus('Read only')
  if (error.code === 'busy') {
    notify('Claude is working on this chat in a terminal on your Mac. Closing it there will lose the current step.', [
      button('Close it and continue here', 'primary', () => openChat(true)),
      button('Just read', 'quiet', hideNotice),
    ])
    return
  }
  const actions = error.code === 'background' || error.code === 'folder_missing' ? [] : [button('Try again', 'quiet', () => openChat(false))]
  notify(error.message, actions)
}

function notify(text, actions = []) {
  $('notice-text').textContent = text
  $('notice-actions').replaceChildren(...actions)
  $('notice').hidden = false
}

function hideNotice() {
  $('notice').hidden = true
}

function setStatus(text, kind = '') {
  if ($('chat-status').textContent !== text) $('chat-status').textContent = text
  $('chat-status').className = kind
}

function isSendingBlocked(isEnabled) {
  return !isEnabled || chat.isSending || mic.isBusy
}

function setComposer(isEnabled) {
  const isBlocked = isSendingBlocked(isEnabled)
  $('prompt').disabled = !isEnabled
  $('send').disabled = isBlocked
  for (const control of document.querySelectorAll('.plan-actions button:not(.link)')) control.disabled = isBlocked
}

function stopPolling() {
  clearTimeout(chat.timer)
  chat.round++
}

async function poll() {
  stopPolling()
  if (document.hidden || !chat.isOpen) return
  const round = chat.round
  let delay = IDLE_DELAY
  try {
    const isWorking = await refresh(round)
    if (isWorking) delay = WORKING_DELAY
  } catch (error) {
    if (error.code === 'login_required') return
    if (error.code !== 'offline' && round === chat.round) notify(error.message)
  }
  if (round === chat.round) chat.timer = setTimeout(poll, delay)
}

async function refresh(round) {
  const query = chat.sentAfter ? `?sentAfter=${encodeURIComponent(chat.sentAfter)}` : ''
  const reply = await request(`${api}/reply${query}`)
  if (round !== chat.round) return false

  if (reply.status === '') {
    chat.isOpen = false
    chat.sentAfter = ''
    showWorking(null)
    showQuestion(null)
    setComposer(false)
    setStatus('Closed')
    notify('Claude closed in this chat.', [button('Open again', 'primary', () => openChat(false))])
    await loadChat(false)
    return false
  }

  if (reply.status === 'waiting') {
    setStatus(STATES.waiting, 'waiting')
    showWorking(reply, false)
    const question = await request(`${api}/question`)
    if (round === chat.round) showQuestion(question.isWaiting ? question : null)
    return true
  }
  showQuestion(null)

  if (!reply.isFinished) {
    const hasPrompt = new Date(reply.promptedAt).getFullYear() > 2000
    const isLost = chat.sentAfter && reply.status === 'idle' && !hasPrompt && Date.now() - chat.sentAt > PICKUP_TIMEOUT
    if (isLost) {
      chat.sentAfter = ''
      notify('Claude has not picked up your last message. Check the chat, then send it again if it is missing.')
      await loadChat(false)
      return false
    }
    setStatus(STATES.busy, 'busy')
    showWorking(reply, true)
    return true
  }

  const version = reply.promptedAt + reply.html
  if (version !== chat.loaded || chat.sentAfter) {
    await loadChat(false)
    if (round !== chat.round) return false
    chat.loaded = version
    chat.sentAfter = ''
  }
  showWorking(null)
  setStatus(STATES.idle)
  return false
}

function showWorking(reply, isLabelled) {
  const parts = reply ? [...reply.updates, reply.html].filter(Boolean) : []
  const version = parts.join('\n')
  const updates = $('working-updates')
  const isNearEnd = $('scroller').scrollHeight - $('scroller').scrollTop - $('scroller').clientHeight < 120
  if (updates.dataset.version !== version) {
    updates.dataset.version = version
    updates.replaceChildren(...parts.map(html => rich(html)))
  }
  const wasHidden = $('working').hidden
  $('working').hidden = !reply
  document.querySelector('.working-label').hidden = !isLabelled
  if (reply && (isNearEnd || wasHidden)) scrollToEnd()
}

function showQuestion(question) {
  const id = question ? question.id : ''
  if (id === chat.questionID) return
  chat.questionID = id
  toggleQuestion(Boolean(question))
  if (!question) return
  $('question-text').textContent = question.text
  $('question-options').replaceChildren(...question.options.map(option => {
    const node = button(option.label, '', () => answer(option.key))
    if (option.detail) node.append(element('small', '', option.detail))
    return node
  }))
  $('question-more').open = !question.options.length || question.options.some(option => option.label.startsWith('['))
  $('question-text').scrollTop = 0
  $('question-plan').hidden = !question.planHtml
  $('question-plan').replaceChildren(rich(question.planHtml))
  $('question-plan').scrollTop = 0
  scrollToEnd()
}

function toggleQuestion(isVisible) {
  if (isVisible) mic.interrupt()
  $('question').hidden = !isVisible
  $('composer').hidden = isVisible
}

async function answer(key) {
  const controls = $('question').querySelectorAll('button')
  controls.forEach(control => { control.disabled = true })
  stopPolling()
  try {
    await request(`${api}/answer`, { questionId: chat.questionID, key })
    hideNotice()
  } catch (error) {
    if (error.code === 'login_required') return
    notify(error.message)
  }
  controls.forEach(control => { control.disabled = false })
  chat.questionID = ''
  toggleQuestion(false)
  poll()
}

async function send(text) {
  const isFromComposer = typeof text !== 'string'
  const prompt = (isFromComposer ? $('prompt').value : text).trim()
  if (!prompt || chat.isSending || !chat.isOpen || mic.isBusy) return false
  let isSent = false
  chat.isSending = true
  setComposer(true)
  stopPolling()
  hideNotice()
  const bubble = element('div', 'message user pending', prompt)
  $('messages').append(bubble)
  if (isFromComposer) {
    $('prompt').value = ''
    resizePrompt()
  }
  scrollToEnd()
  try {
    const { sentAt } = await request(`${api}/prompts`, { prompt, plan: isFromComposer && $('plan').checked })
    chat.sentAfter = sentAt
    chat.sentAt = Date.now()
    bubble.classList.remove('pending')
    isSent = true
    if (isFromComposer) {
      sessionStorage.removeItem(`draft:${sessionID}`)
      $('plan').checked = false
    }
  } catch (error) {
    bubble.remove()
    if (isFromComposer && !$('prompt').value) $('prompt').value = prompt
    resizePrompt()
    if (error.code === 'offline') notify('The connection dropped. Your message may have been sent, so check the chat before sending it again.')
    else if (error.code === 'not_open') {
      chat.isOpen = false
      notify(error.message, [button('Open again', 'primary', () => openChat(false))])
    } else if (error.code !== 'login_required') notify(error.message)
  }
  chat.isSending = false
  setComposer(chat.isOpen)
  poll()
  return isSent
}

function resizePrompt() {
  const prompt = $('prompt')
  prompt.style.height = 'auto'
  prompt.style.height = `${prompt.scrollHeight + 2}px`
}

$('composer').addEventListener('submit', event => {
  event.preventDefault()
  send()
})
$('prompt').addEventListener('input', () => {
  resizePrompt()
  sessionStorage.setItem(`draft:${sessionID}`, $('prompt').value)
})
$('prompt').addEventListener('keydown', event => {
  const hasKeyboard = matchMedia('(hover: hover) and (pointer: fine)').matches
  if (event.key !== 'Enter' || event.isComposing || event.shiftKey) return
  if (hasKeyboard || event.metaKey || event.ctrlKey) {
    event.preventDefault()
    send()
  }
})
$('question').addEventListener('click', event => {
  const key = event.target.dataset.key
  if (key) answer(key)
})
$('earlier').addEventListener('click', async () => {
  const scroller = $('scroller')
  const fromEnd = scroller.scrollHeight - scroller.scrollTop
  chat.limit *= 4
  $('earlier').disabled = true
  await loadChat(false).catch(error => notify(error.message))
  $('earlier').disabled = false
  scroller.scrollTop = scroller.scrollHeight - fromEnd
})
$('login-form').addEventListener('submit', event => {
  event.preventDefault()
  const value = $('login-link').value.trim()
  login(value.includes('#key=') ? value.split('#key=')[1] : value)
})

async function login(key) {
  try {
    await request('/api/login', { key })
  } catch (error) {
    if (error.code !== 'login_required') showLogin(error.message)
    return
  }
  start()
}

function start() {
  if (sessionID) showChat()
  else showList()
}

const key = new URLSearchParams(location.hash.slice(1)).get('key')
if (key) {
  history.replaceState(null, '', location.pathname)
  login(key)
} else {
  start()
}

document.addEventListener('visibilitychange', () => {
  if (document.hidden) mic.interrupt()
  if (!document.hidden && sessionID && !$('chat').hidden) loadFeatures()
  if (document.hidden) stopPolling()
  else if (chat.isOpen && !chat.isSending) poll()
})
