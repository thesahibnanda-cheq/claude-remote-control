package transcribeService

import (
	"context"
	"encoding/binary"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	whisperClient "github.com/thesahibnanda-cheq/claude-remote-control/package/client/whisper"
)

type fakeWhisper struct {
	text     string
	err      error
	block    chan struct{}
	running  atomic.Int32
	most     atomic.Int32
	requests atomic.Int32
	mu       sync.Mutex
	received whisperClient.TranscribeRequest
}

func (f *fakeWhisper) Transcribe(ctx context.Context, req whisperClient.TranscribeRequest) (whisperClient.TranscribeResponse, error) {
	f.requests.Add(1)
	now := f.running.Add(1)
	defer f.running.Add(-1)
	for {
		most := f.most.Load()
		if now <= most || f.most.CompareAndSwap(most, now) {
			break
		}
	}
	f.mu.Lock()
	f.received = req
	f.mu.Unlock()
	if f.block != nil {
		select {
		case <-f.block:
		case <-ctx.Done():
			return whisperClient.TranscribeResponse{}, ctx.Err()
		}
	}
	return whisperClient.TranscribeResponse{Text: f.text}, f.err
}

func wav(samples int) []byte {
	return pcmWAV(samples, func(i int) int16 {
		if i%2 == 0 {
			return 3000
		}
		return -3000
	})
}

func pcmWAV(samples int, sample func(i int) int16) []byte {
	data := make([]byte, 44+samples*2)
	copy(data[0:], "RIFF")
	binary.LittleEndian.PutUint32(data[4:], uint32(len(data)-8))
	copy(data[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(data[16:], 16)
	binary.LittleEndian.PutUint16(data[20:], 1)
	binary.LittleEndian.PutUint16(data[22:], 1)
	binary.LittleEndian.PutUint32(data[24:], 16000)
	binary.LittleEndian.PutUint32(data[28:], 32000)
	binary.LittleEndian.PutUint16(data[32:], 2)
	binary.LittleEndian.PutUint16(data[34:], 16)
	copy(data[36:], "data")
	binary.LittleEndian.PutUint32(data[40:], uint32(samples*2))
	for i := range samples {
		binary.LittleEndian.PutUint16(data[44+i*2:], uint16(sample(i)))
	}
	return data
}

func TestTranscribe(t *testing.T) {
	tests := []struct {
		name string
		text string
		want string
	}{
		{"speech", " Fix the failing test, please.\n", "Fix the failing test, please."},
		{"silence", " [BLANK_AUDIO]\n", ""},
		{"only a sound", " (wind blowing)", ""},
		{"speech with a sound", " [Music] Fix it.", "[Music] Fix it."},
		{"several sounds", " [Music] [Music]", ""},
		{"several segments", " Ask not what your country can do for you.\n Ask what you can do for your country.\n", "Ask not what your country can do for you. Ask what you can do for your country."},
		{"mixed sound tags", " (wind) [BLANK_AUDIO]\n", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			whisper := &fakeWhisper{text: tt.text}
			audio := wav(16000)
			got, err := NewService(whisper).Transcribe(context.Background(), TranscribeRequest{Audio: audio})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.Text != tt.want {
				t.Errorf("got %q, want %q", got.Text, tt.want)
			}
			if whisper.received.AudioFormat != whisperClient.AudioFormatWav || len(whisper.received.AudioDataBytes) != len(audio) {
				t.Errorf("got request %s with %d bytes, want wav with %d", whisper.received.AudioFormat, len(whisper.received.AudioDataBytes), len(audio))
			}
		})
	}
}

func TestTranscribe_SilenceIsNotSentToWhisper(t *testing.T) {
	tests := []struct {
		name       string
		audio      []byte
		wantCalled bool
	}{
		{"digital silence", pcmWAV(16000, func(int) int16 { return 0 }), false},
		{"faint hiss", pcmWAV(16000, func(i int) int16 { return int16(i%7 - 3) }), false},
		{"quiet speech", pcmWAV(16000, func(i int) int16 {
			if i%2 == 0 {
				return 400
			}
			return -400
		}), true},
		{"silence with a short word", pcmWAV(16000, func(i int) int16 {
			if i >= 8000 && i < 9600 && i%2 == 0 {
				return 6000
			}
			return 0
		}), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			whisper := &fakeWhisper{text: " you"}
			got, err := NewService(whisper).Transcribe(context.Background(), TranscribeRequest{Audio: tt.audio})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if called := whisper.requests.Load() == 1; called != tt.wantCalled {
				t.Errorf("whisper called: got %v, want %v", called, tt.wantCalled)
			}
			if !tt.wantCalled && got.Text != "" {
				t.Errorf("got text %q for silence, want none", got.Text)
			}
		})
	}
}

func TestTranscribe_RefusesBadAudio(t *testing.T) {
	tests := []struct {
		name    string
		audio   []byte
		wantErr error
	}{
		{"nothing", nil, ErrEmptyAudio},
		{"only a header", wav(0), ErrEmptyAudio},
		{"not wav", append([]byte("ID3"), make([]byte, 100)...), ErrNotWAV},
		{"riff but not wave", append([]byte("RIFF\x00\x00\x00\x00AVI "), make([]byte, 100)...), ErrNotWAV},
		{"too long", wav(MaxAudioBytes / 2), ErrAudioTooLarge},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			whisper := &fakeWhisper{}
			if _, err := NewService(whisper).Transcribe(context.Background(), TranscribeRequest{Audio: tt.audio}); !errors.Is(err, tt.wantErr) {
				t.Errorf("got error %v, want %v", err, tt.wantErr)
			}
			if count := whisper.requests.Load(); count != 0 {
				t.Errorf("sent %d requests to whisper, want none", count)
			}
		})
	}
}

func TestTranscribe_WhisperFails(t *testing.T) {
	failure := errors.New("send audio to whisper: connection refused")
	_, err := NewService(&fakeWhisper{err: failure}).Transcribe(context.Background(), TranscribeRequest{Audio: wav(10)})
	if !errors.Is(err, ErrWhisperFailed) || !errors.Is(err, failure) {
		t.Errorf("got error %v, want %v wrapping %v", err, ErrWhisperFailed, failure)
	}
}

func TestTranscribe_CancelledByTheCaller(t *testing.T) {
	whisper := &fakeWhisper{block: make(chan struct{})}
	defer close(whisper.block)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	started := time.Now()
	_, err := NewService(whisper).Transcribe(ctx, TranscribeRequest{Audio: wav(10)})
	if !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrWhisperFailed) {
		t.Errorf("got error %v, want only %v", err, context.DeadlineExceeded)
	}
	if took := time.Since(started); took > time.Second {
		t.Errorf("took %v, want the caller to get its answer at once", took)
	}
}

func TestTranscribe_CancelledWorkStillHoldsTheSlot(t *testing.T) {
	whisper := &fakeWhisper{text: "done", block: make(chan struct{})}
	service := NewService(whisper)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := service.Transcribe(ctx, TranscribeRequest{Audio: wav(10)}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("first request: got error %v, want %v", err, context.DeadlineExceeded)
	}

	next := make(chan error, 1)
	go func() {
		_, err := service.Transcribe(context.Background(), TranscribeRequest{Audio: wav(10)})
		next <- err
	}()
	time.Sleep(200 * time.Millisecond)
	if count := whisper.requests.Load(); count != 1 {
		t.Errorf("whisper got %d requests while the cancelled one was still running, want 1", count)
	}
	close(whisper.block)
	if err := <-next; err != nil {
		t.Errorf("next request: unexpected error %v", err)
	}
	if most := whisper.most.Load(); most != 1 {
		t.Errorf("at most %d ran together in whisper, want 1", most)
	}
}

func TestTranscribe_OneAtATime(t *testing.T) {
	whisper := &fakeWhisper{text: "done", block: make(chan struct{})}
	service := NewService(whisper)
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := service.Transcribe(context.Background(), TranscribeRequest{Audio: wav(10)})
			errs <- err
		}()
	}
	time.Sleep(200 * time.Millisecond)
	if running := whisper.running.Load(); running != 1 {
		t.Errorf("got %d transcriptions running together, want 1", running)
	}
	close(whisper.block)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}
	}
	if most := whisper.most.Load(); most != 1 {
		t.Errorf("at most %d ran together, want 1", most)
	}
}

func TestTranscribe_GivesUpWhileWaiting(t *testing.T) {
	whisper := &fakeWhisper{text: "done", block: make(chan struct{})}
	service := NewService(whisper)
	first := make(chan error, 1)
	go func() {
		_, err := service.Transcribe(context.Background(), TranscribeRequest{Audio: wav(10)})
		first <- err
	}()
	time.Sleep(100 * time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := service.Transcribe(ctx, TranscribeRequest{Audio: wav(10)}); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("waiting request: got error %v, want %v", err, context.DeadlineExceeded)
	}
	if count := whisper.requests.Load(); count != 1 {
		t.Errorf("whisper got %d requests, want only the first", count)
	}
	close(whisper.block)
	if err := <-first; err != nil {
		t.Errorf("first request: unexpected error %v", err)
	}
	if _, err := service.Transcribe(context.Background(), TranscribeRequest{Audio: wav(10)}); err != nil {
		t.Errorf("after the queue cleared: unexpected error %v", err)
	}
}
