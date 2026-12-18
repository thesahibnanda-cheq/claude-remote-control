package remoteApp

import (
	"context"
	"log"

	whisperClient "github.com/thesahibnanda-cheq/claude-remote-control/package/client/whisper"
	httpServer "github.com/thesahibnanda-cheq/claude-remote-control/package/server"
	transcribeService "github.com/thesahibnanda-cheq/claude-remote-control/package/services/transcribe"
	whisperService "github.com/thesahibnanda-cheq/claude-remote-control/package/services/whisper"
)

type speech struct {
	transcriber transcribeService.Service
	done        <-chan struct{}
	stop        func()
}

func (a *App) startWhisper(ctx context.Context) (speech, error) {
	server, err := whisperService.NewService(whisperService.Config{ModelPath: a.WhisperModel, Language: a.WhisperLanguage}).Start(ctx)
	if err != nil {
		return speech{}, err
	}
	client, err := whisperClient.NewClient(whisperClient.Config{BaseURL: server.URL})
	if err != nil {
		server.Stop()
		return speech{}, err
	}
	return speech{transcriber: transcribeService.NewService(client), done: server.Done(), stop: server.Stop}, nil
}

func (a *App) runSpeech(ctx context.Context, remote *httpServer.Server) (stop func()) {
	starting, cancel := context.WithCancel(ctx)
	finished := make(chan struct{})
	var started speech
	go func() {
		defer close(finished)
		running, err := a.startSpeech(starting)
		if err != nil {
			if starting.Err() == nil {
				log.Printf("voice input is off: %v", err)
			}
			return
		}
		started = running
		remote.SetTranscriber(running.transcriber)
		select {
		case <-running.done:
			remote.SetTranscriber(nil)
			log.Print("voice input is off: whisper-server stopped")
		case <-starting.Done():
		}
	}()
	return func() {
		cancel()
		<-finished
		remote.SetTranscriber(nil)
		if started.stop != nil {
			started.stop()
		}
	}
}
