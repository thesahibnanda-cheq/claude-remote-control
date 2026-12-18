import { Recorder } from './recorder.js'

const MAX_SECONDS = 180
const TICK_DELAY = 250
const NO_SPEECH = 'No speech was heard. Try again a little closer to the microphone.'

export class MicController {
  #elements
  #transcribe
  #insertText
  #notify
  #onChange
  #recorder
  #state = 'idle'
  #generation = 0
  #abort = null
  #timer = 0
  #startedAt = 0
  #level = 0
  #levelFrame = 0

  constructor({ elements, transcribe, insertText, notify, onChange }) {
    this.#elements = elements
    this.#transcribe = transcribe
    this.#insertText = insertText
    this.#notify = notify
    this.#onChange = onChange
    this.#recorder = new Recorder({ onLevel: level => this.#showLevel(level), onInterrupted: () => this.finish() })
    elements.button.addEventListener('click', () => this.start())
    elements.done.addEventListener('click', () => this.finish())
    elements.cancel.addEventListener('click', () => this.cancel())
  }

  get isBusy() {
    return this.#state !== 'idle'
  }

  get isRecording() {
    return this.#state === 'recording'
  }

  interrupt() {
    if (this.#state === 'starting') this.cancel()
    else if (this.#state === 'recording') this.finish()
  }

  setAvailable(isAvailable) {
    const canRecord = Boolean(isAvailable) && Recorder.isSupported()
    this.#elements.button.hidden = !canRecord
    if (!canRecord && (this.#state === 'starting' || this.#state === 'recording')) this.cancel()
  }

  async start() {
    if (this.#state !== 'idle') return
    const generation = ++this.#generation
    this.#setState('starting')
    try {
      await this.#recorder.start()
    } catch (error) {
      if (generation !== this.#generation) return
      this.#setState('idle')
      if (error.code !== 'cancelled') this.#notify(error.message)
      return
    }
    if (generation !== this.#generation) return
    this.#startedAt = Date.now()
    this.#timer = setInterval(() => this.#tick(), TICK_DELAY)
    this.#setState('recording')
  }

  async finish() {
    if (this.#state !== 'recording') return
    const generation = this.#generation
    clearInterval(this.#timer)
    this.#setState('transcribing')
    let audio
    try {
      audio = await this.#recorder.stop()
    } catch (error) {
      if (generation !== this.#generation) return
      this.#setState('idle')
      if (error.code !== 'cancelled') this.#notify(error.message)
      return
    }
    if (generation !== this.#generation) return

    const abort = new AbortController()
    this.#abort = abort
    try {
      const text = await this.#transcribe(audio, abort.signal)
      if (generation !== this.#generation) return
      if (text) this.#insertText(text)
      else this.#notify(NO_SPEECH)
    } catch (error) {
      if (generation === this.#generation && error.name !== 'AbortError') this.#notify(error.message)
    } finally {
      if (generation === this.#generation) {
        this.#abort = null
        this.#setState('idle')
      }
    }
  }

  cancel() {
    if (this.#state === 'idle') return
    this.#generation++
    clearInterval(this.#timer)
    this.#recorder.cancel()
    this.#abort?.abort()
    this.#abort = null
    this.#setState('idle')
  }

  #tick() {
    const seconds = Math.floor((Date.now() - this.#startedAt) / 1000)
    this.#elements.time.textContent = `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, '0')}`
    if (seconds >= MAX_SECONDS) this.finish()
  }

  #showLevel(level) {
    this.#level = level
    if (this.#levelFrame) return
    this.#levelFrame = requestAnimationFrame(() => {
      this.#levelFrame = 0
      const scale = this.#state === 'recording' ? Math.min(1, this.#level * 5) : 0
      this.#elements.level.style.transform = `scaleX(${scale.toFixed(3)})`
    })
  }

  #setState(state) {
    this.#state = state
    const { button, bar, row, label, time, meter, done } = this.#elements
    const isActive = state !== 'idle'
    bar.hidden = !isActive
    row.hidden = isActive
    button.disabled = isActive
    done.disabled = state !== 'recording'
    meter.hidden = time.hidden = state !== 'recording'
    label.textContent = { starting: 'Starting the microphone…', recording: 'Recording', transcribing: 'Transcribing…' }[state] || ''
    bar.dataset.state = state
    if (state === 'recording') time.textContent = '0:00'
    if (state !== 'recording') this.#elements.level.style.transform = 'scaleX(0)'
    this.#onChange(state)
  }
}
