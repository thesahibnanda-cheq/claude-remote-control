import { Resampler, encodeWav, levelOf, TARGET_RATE } from './wav.js'

const WORKLET_URL = '/assets/wav-worklet.js'
const FLUSH_TIMEOUT = 1000

const MESSAGES = {
  denied: 'Allow the microphone for this page in your browser settings, then try again.',
  no_mic: 'No microphone was found on this phone.',
  mic_in_use: 'The microphone is being used by another app.',
  empty: 'Nothing was recorded. Try again.',
  failed: 'The microphone could not be started.',
}

export class RecorderError extends Error {
  constructor(code, message = MESSAGES[code] || '') {
    super(message)
    this.name = 'RecorderError'
    this.code = code
  }
}

export class Recorder {
  #onLevel
  #onInterrupted
  #state = 'idle'
  #context = null
  #stream = null
  #source = null
  #node = null
  #mute = null
  #resampler = null
  #flushed = null

  static isSupported() {
    return Boolean(window.isSecureContext && navigator.mediaDevices?.getUserMedia && window.AudioWorkletNode && window.AudioContext)
  }

  constructor({ onLevel = () => {}, onInterrupted = () => {} } = {}) {
    this.#onLevel = onLevel
    this.#onInterrupted = onInterrupted
  }

  get isRecording() {
    return this.#state === 'recording'
  }

  async start() {
    if (this.#state !== 'idle') throw new RecorderError('busy', 'Already recording.')
    this.#state = 'starting'
    let context = null
    try {
      context = new AudioContext()
      this.#context = context
      const resuming = context.resume().catch(() => {})
      const stream = await navigator.mediaDevices.getUserMedia({
        audio: { channelCount: 1, echoCancellation: true, noiseSuppression: true, autoGainControl: true },
      })
      if (this.#context !== context) {
        stopTracks(stream)
        throw new RecorderError('cancelled')
      }
      this.#stream = stream
      await context.audioWorklet.addModule(WORKLET_URL)
      await resuming
      if (this.#context !== context) throw new RecorderError('cancelled')

      this.#resampler = new Resampler(context.sampleRate, TARGET_RATE)
      this.#source = context.createMediaStreamSource(stream)
      this.#node = new AudioWorkletNode(context, 'capture', { numberOfInputs: 1, numberOfOutputs: 1, channelCount: 1, channelCountMode: 'explicit', channelInterpretation: 'speakers' })
      this.#mute = context.createGain()
      this.#mute.gain.value = 0
      this.#node.port.onmessage = ({ data }) => this.#receive(data)
      this.#source.connect(this.#node)
      this.#node.connect(this.#mute).connect(context.destination)
      for (const track of stream.getAudioTracks()) track.addEventListener('ended', () => this.#interrupted(context))
      this.#state = 'recording'
    } catch (error) {
      if (this.#context === context) this.#release()
      throw toRecorderError(error)
    }
  }

  async stop() {
    if (this.#state !== 'recording') throw new RecorderError('cancelled')
    this.#state = 'stopping'
    const context = this.#context
    await new Promise(resolve => {
      this.#flushed = resolve
      this.#node.port.postMessage('flush')
      setTimeout(resolve, FLUSH_TIMEOUT)
    })
    if (this.#context !== context) throw new RecorderError('cancelled')
    const resampler = this.#resampler
    this.#release()
    if (!resampler.sampleCount) throw new RecorderError('empty')
    return encodeWav(resampler.chunks, TARGET_RATE)
  }

  cancel() {
    this.#release()
  }

  #receive(data) {
    if (data === 'flushed') {
      this.#flushed?.()
      return
    }
    if (!this.#resampler || this.#state === 'idle') return
    this.#resampler.push(data)
    this.#onLevel(levelOf(data))
  }

  #interrupted(context) {
    if (this.#context === context && this.#state === 'recording') this.#onInterrupted()
  }

  #release() {
    const context = this.#context
    this.#node?.port.close()
    this.#node?.disconnect()
    this.#source?.disconnect()
    this.#mute?.disconnect()
    stopTracks(this.#stream)
    this.#context = this.#stream = this.#source = this.#node = this.#mute = this.#resampler = this.#flushed = null
    this.#state = 'idle'
    context?.close().catch(() => {})
  }
}

function stopTracks(stream) {
  for (const track of stream?.getTracks() || []) track.stop()
}

function toRecorderError(error) {
  if (error instanceof RecorderError) return error
  switch (error?.name) {
    case 'NotAllowedError':
    case 'SecurityError':
      return new RecorderError('denied')
    case 'NotFoundError':
    case 'OverconstrainedError':
      return new RecorderError('no_mic')
    case 'NotReadableError':
    case 'AbortError':
      return new RecorderError('mic_in_use')
    default:
      return new RecorderError('failed')
  }
}
