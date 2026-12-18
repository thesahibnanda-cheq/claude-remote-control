import { test } from 'node:test'
import assert from 'node:assert/strict'
import { Resampler, encodeWav, levelOf, TARGET_RATE } from '../web/wav.js'

const constant = (length, value) => new Float32Array(length).fill(value)
const sine = (length, rate, frequency, amplitude) => Float32Array.from({ length }, (_, i) => amplitude * Math.sin(2 * Math.PI * frequency * i / rate))
const join = chunks => Int16Array.from(chunks.flatMap(chunk => [...chunk]))

function resample(samples, fromRate, sizes) {
  const resampler = new Resampler(fromRate)
  let offset = 0
  for (let i = 0; offset < samples.length; i++) {
    const size = sizes[i % sizes.length]
    resampler.push(samples.subarray(offset, offset + size))
    offset += size
  }
  return resampler
}

test('48 kHz becomes exactly 16 kHz whatever the chunk sizes', () => {
  const samples = constant(48000, 0.5)
  const whole = join(resample(samples, 48000, [48000]).chunks)
  const pieces = resample(samples, 48000, [1000, 7, 4993, 128, 1])
  assert.equal(whole.length, 16000)
  assert.equal(pieces.sampleCount, 16000)
  assert.deepEqual(join(pieces.chunks), whole)
  assert.ok(whole.every(value => value === 16384))
})

test('44.1 kHz keeps its length and does not depend on chunking', () => {
  const samples = sine(44100, 44100, 440, 0.5)
  const whole = join(resample(samples, 44100, [44100]).chunks)
  assert.equal(whole.length, 16000)
  assert.deepEqual(join(resample(samples, 44100, [333, 2048, 5]).chunks), whole)
})

test('speech-range sound keeps its loudness', () => {
  const samples = sine(48000, 48000, 440, 0.5)
  const output = join(resample(samples, 48000, [2048]).chunks)
  const rms = Math.sqrt(output.reduce((sum, value) => sum + (value / 32768) ** 2, 0) / output.length)
  assert.ok(Math.abs(rms - 0.5 / Math.SQRT2) < 0.02, `rms ${rms}`)
})

test('a slower microphone is stretched to 16 kHz', () => {
  const resampler = resample(constant(8000, -0.25), 8000, [800])
  assert.equal(resampler.sampleCount, 16000)
  assert.ok(join(resampler.chunks).every(value => value === -8192))
})

test('loud sound is clipped instead of wrapping around', () => {
  const output = join(resample(Float32Array.from([1.5, 1.5, 1.5, -1.5, -1.5, -1.5]), 48000, [6]).chunks)
  assert.deepEqual([...output], [32767, -32768])
})

test('an empty push changes nothing', () => {
  const resampler = new Resampler(48000)
  resampler.push(new Float32Array(0))
  assert.equal(resampler.sampleCount, 0)
  assert.deepEqual(resampler.chunks, [])
})

test('bad sample rates are refused', () => {
  for (const rate of [0, -1, Number.NaN, Infinity]) assert.throws(() => new Resampler(rate), RangeError)
})

test('the WAV file has a correct header and the samples', () => {
  const bytes = encodeWav([Int16Array.from([1, -2]), Int16Array.from([32767])], TARGET_RATE)
  assert.ok(bytes instanceof Uint8Array)
  const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength)
  const text = (offset, length) => String.fromCharCode(...bytes.subarray(offset, offset + length))
  assert.equal(bytes.length, 44 + 6)
  assert.equal(text(0, 4), 'RIFF')
  assert.equal(view.getUint32(4, true), 36 + 6)
  assert.equal(text(8, 8), 'WAVEfmt ')
  assert.equal(view.getUint32(16, true), 16)
  assert.equal(view.getUint16(20, true), 1)
  assert.equal(view.getUint16(22, true), 1)
  assert.equal(view.getUint32(24, true), 16000)
  assert.equal(view.getUint32(28, true), 32000)
  assert.equal(view.getUint16(32, true), 2)
  assert.equal(view.getUint16(34, true), 16)
  assert.equal(text(36, 4), 'data')
  assert.equal(view.getUint32(40, true), 6)
  assert.deepEqual([view.getInt16(44, true), view.getInt16(46, true), view.getInt16(48, true)], [1, -2, 32767])
})

test('the level is 0 for silence and about 0.7 for a full sine', () => {
  assert.equal(levelOf(new Float32Array(128)), 0)
  assert.equal(levelOf(new Float32Array(0)), 0)
  assert.ok(Math.abs(levelOf(sine(4800, 48000, 100, 1)) - Math.SQRT1_2) < 0.01)
})
