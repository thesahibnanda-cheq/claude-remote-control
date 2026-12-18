package whisperClient

type AudioFormat string

const (
	AudioFormatWav  AudioFormat = "wav"
	AudioFormatMp3  AudioFormat = "mp3"
	AudioFormatFlac AudioFormat = "flac"
	AudioFormatOgg  AudioFormat = "ogg"
)

func (a AudioFormat) IsValid() bool {
	switch a {
	case AudioFormatWav, AudioFormatMp3, AudioFormatFlac, AudioFormatOgg:
		return true
	default:
		return false
	}
}

func (a AudioFormat) FileName() string {
	switch a {
	case AudioFormatWav:
		return "audio.wav"
	case AudioFormatMp3:
		return "audio.mp3"
	case AudioFormatFlac:
		return "audio.flac"
	case AudioFormatOgg:
		return "audio.ogg"
	default:
		return "audio.unknown"
	}
}

func (a AudioFormat) AudioContentType() string {
	switch a {
	case AudioFormatWav:
		return "audio/wav"
	case AudioFormatMp3:
		return "audio/mpeg"
	case AudioFormatFlac:
		return "audio/flac"
	case AudioFormatOgg:
		return "audio/ogg"
	default:
		return "application/octet-stream"
	}
}
