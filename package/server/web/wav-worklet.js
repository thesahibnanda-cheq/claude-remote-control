const BATCH_SIZE = 2048

class CaptureProcessor extends AudioWorkletProcessor {
  constructor() {
    super()
    this.buffer = new Float32Array(BATCH_SIZE)
    this.filled = 0
    this.port.onmessage = ({ data }) => {
      if (data !== 'flush') return
      this.flush()
      this.port.postMessage('flushed')
    }
  }

  process(inputs) {
    const channel = inputs[0] && inputs[0][0]
    if (!channel) return true
    for (let i = 0; i < channel.length; i++) {
      this.buffer[this.filled++] = channel[i]
      if (this.filled === BATCH_SIZE) this.flush()
    }
    return true
  }

  flush() {
    if (!this.filled) return
    const samples = this.buffer.slice(0, this.filled)
    this.filled = 0
    this.port.postMessage(samples, [samples.buffer])
  }
}

registerProcessor('capture', CaptureProcessor)
