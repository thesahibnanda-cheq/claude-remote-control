package transcribeService

import (
	"encoding/binary"
	"testing"
)

func withChunkBeforeData(audio []byte) []byte {
	list := append([]byte("LIST"), 0, 0, 0, 0)
	binary.LittleEndian.PutUint32(list[4:], 5)
	list = append(list, 'I', 'N', 'F', 'O', 'x', 0)
	result := append([]byte{}, audio[:36]...)
	result = append(result, list...)
	return append(result, audio[36:]...)
}

func TestIsSilent(t *testing.T) {
	silent := pcmWAV(16000, func(int) int16 { return 0 })
	loud := wav(16000)
	eightBit := append([]byte{}, silent...)
	binary.LittleEndian.PutUint16(eightBit[34:], 8)
	tests := []struct {
		name  string
		audio []byte
		want  bool
	}{
		{"silence", silent, true},
		{"speech", loud, false},
		{"silence after a LIST section", withChunkBeforeData(silent), true},
		{"speech after a LIST section", withChunkBeforeData(loud), false},
		{"8-bit audio is left to whisper", eightBit, false},
		{"no data section", silent[:36], false},
		{"data size larger than the file", append(silent[:40], 0xff, 0xff, 0xff, 0x7f, 0, 0), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isSilent(tt.audio); got != tt.want {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}
