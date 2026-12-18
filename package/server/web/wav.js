export const TARGET_RATE = 16000

const HEADER_BYTES = 44

export class Resampler {
  #ratio
  #pending = new Float32Array(0)
  #consumed = 0
  #produced = 0
  #chunks = []
  #sampleCount = 0

  constructor(fromRate, toRate = TARGET_RATE) {
    if (!Number.isFinite(fromRate) || fromRate <= 0 || !Number.isFinite(toRate) || toRate <= 0) {
      throw new RangeError(`Cannot resample from ${fromRate} Hz to ${toRate} Hz.`)
    }
    this.#ratio = fromRate / toRate
  }

  get chunks() {
    return this.#chunks
  }

  get sampleCount() {
    return this.#sampleCount
  }

  push(samples) {
    if (!samples.length) return
    const input = new Float32Array(this.#pending.length + samples.length)
    input.set(this.#pending)
    input.set(samples, this.#pending.length)

    const output = new Int16Array(Math.ceil(input.length / this.#ratio) + 1)
    let written = 0
    for (;;) {
      const start = Math.floor(this.#produced * this.#ratio) - this.#consumed
      const end = Math.floor((this.#produced + 1) * this.#ratio) - this.#consumed
      if (end > start ? end > input.length : start >= input.length) break
      output[written++] = toInt16(end > start ? average(input, start, end) : input[start])
      this.#produced++
    }

    const kept = Math.floor(this.#produced * this.#ratio) - this.#consumed
    this.#pending = input.slice(kept)
    this.#consumed += kept
    if (written) {
      this.#chunks.push(output.slice(0, written))
      this.#sampleCount += written
    }
  }
}

export function encodeWav(chunks, sampleRate) {
  const sampleCount = chunks.reduce((total, chunk) => total + chunk.length, 0)
  const bytes = new Uint8Array(HEADER_BYTES + sampleCount * 2)
  const view = new DataView(bytes.buffer)
  const writeText = (offset, text) => {
    for (let i = 0; i < text.length; i++) bytes[offset + i] = text.charCodeAt(i)
  }
  writeText(0, 'RIFF')
  view.setUint32(4, 36 + sampleCount * 2, true)
  writeText(8, 'WAVEfmt ')
  view.setUint32(16, 16, true)
  view.setUint16(20, 1, true)
  view.setUint16(22, 1, true)
  view.setUint32(24, sampleRate, true)
  view.setUint32(28, sampleRate * 2, true)
  view.setUint16(32, 2, true)
  view.setUint16(34, 16, true)
  writeText(36, 'data')
  view.setUint32(40, sampleCount * 2, true)
  let offset = HEADER_BYTES
  for (const chunk of chunks) {
    for (const sample of chunk) {
      view.setInt16(offset, sample, true)
      offset += 2
    }
  }
  return bytes
}

export function levelOf(samples) {
  if (!samples.length) return 0
  let sum = 0
  for (const sample of samples) sum += sample * sample
  return Math.sqrt(sum / samples.length)
}

function average(samples, start, end) {
  let sum = 0
  for (let i = start; i < end; i++) sum += samples[i]
  return sum / (end - start)
}

function toInt16(sample) {
  const clamped = Math.max(-1, Math.min(1, sample))
  return clamped < 0 ? Math.round(clamped * 32768) : Math.round(clamped * 32767)
}
