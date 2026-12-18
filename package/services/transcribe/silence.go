package transcribeService

import (
	"encoding/binary"
	"math"
)

const (
	_silenceLevel   = 0.002
	_windowsPerSec  = 10
	_pcmFormat      = 1
	_extensibleWAV  = 0xFFFE
	_bitsPerSample  = 16
	_firstChunkByte = 12
)

type pcmAudio struct {
	channels   int
	sampleRate int
	samples    []byte
}

func isSilent(audio []byte) bool {
	pcm, ok := readPCM(audio)
	if !ok {
		return false
	}
	frameBytes := pcm.channels * 2
	window := max(1, pcm.sampleRate/_windowsPerSec) * frameBytes
	for start := 0; start < len(pcm.samples); start += window {
		end := min(start+window, len(pcm.samples))
		if levelOf(pcm.samples[start:end]) >= _silenceLevel {
			return false
		}
	}
	return true
}

func levelOf(samples []byte) float64 {
	count := len(samples) / 2
	if count == 0 {
		return 0
	}
	sum := 0.0
	for i := 0; i < count; i++ {
		value := float64(int16(binary.LittleEndian.Uint16(samples[i*2:]))) / 32768
		sum += value * value
	}
	return math.Sqrt(sum / float64(count))
}

func readPCM(audio []byte) (pcmAudio, bool) {
	var pcm pcmAudio
	hasFormat := false
	for offset := _firstChunkByte; offset+8 <= len(audio); {
		id := string(audio[offset : offset+4])
		size := int(binary.LittleEndian.Uint32(audio[offset+4:]))
		body := audio[offset+8:]
		if size < 0 || size > len(body) {
			size = len(body)
		}
		switch id {
		case "fmt ":
			if size < 16 {
				return pcm, false
			}
			format := binary.LittleEndian.Uint16(body)
			pcm.channels = int(binary.LittleEndian.Uint16(body[2:]))
			pcm.sampleRate = int(binary.LittleEndian.Uint32(body[4:]))
			bits := binary.LittleEndian.Uint16(body[14:])
			hasFormat = (format == _pcmFormat || format == _extensibleWAV) && bits == _bitsPerSample && pcm.channels > 0 && pcm.sampleRate > 0
		case "data":
			pcm.samples = body[:size]
			return pcm, hasFormat
		}
		offset += 8 + size + size%2
	}
	return pcm, false
}
