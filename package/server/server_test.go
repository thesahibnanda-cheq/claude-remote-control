package httpServer

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	providerService "github.com/thesahibnanda-cheq/claude-remote-control/package/services/provider"
	receiverService "github.com/thesahibnanda-cheq/claude-remote-control/package/services/receiver"
	claudeUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/claude"
	jsonUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/json"
)

const (
	testKey    = "correct-key"
	publicHost = "four-words.trycloudflare.com"
)

var sentAt = time.Date(2026, 12, 17, 10, 0, 0, 123000000, time.UTC)

type fakeProvider struct {
	providerService.Service
	replyRequest providerService.GetReplyRequest
	isClosed     bool
	chat         []claudeUtils.ChatMessage
	err          error
}

func (f *fakeProvider) GetAllSessions(context.Context) (providerService.GetAllSessionsResponse, error) {
	return providerService.GetAllSessionsResponse{Sessions: []providerService.Session{
		{SessionID: "live", Title: "Live chat", Directory: "/work/a", IsLive: true, Status: "waiting", WaitingFor: "permission prompt", StartedAt: sentAt},
		{SessionID: "old", Title: "Old chat", Directory: "/work/b", EndedAt: sentAt},
	}}, f.err
}

func (f *fakeProvider) GetChat(_ context.Context, req providerService.GetChatRequest) (providerService.GetChatResponse, error) {
	if req.SessionID == "missing" {
		return providerService.GetChatResponse{}, claudeUtils.ErrTranscriptNotFound
	}
	if f.chat != nil {
		return providerService.GetChatResponse{Messages: f.chat}, f.err
	}
	return providerService.GetChatResponse{Messages: []claudeUtils.ChatMessage{
		{Role: claudeUtils.RoleUser, Text: "one <b>", SentAt: sentAt},
		{Role: claudeUtils.RoleClaude, Text: "**two** <script>alert(1)</script> [x](javascript:alert(1))", SentAt: sentAt},
		{Role: claudeUtils.RoleUser, Text: "three", SentAt: sentAt},
	}}, f.err
}

func TestChat_MarksThePlan(t *testing.T) {
	provider := &fakeProvider{chat: []claudeUtils.ChatMessage{
		{Role: claudeUtils.RoleUser, Text: "plan something", SentAt: sentAt},
		{Role: claudeUtils.RoleClaude, Text: "# The plan\n\n- one", SentAt: sentAt, IsPlan: true},
	}}
	client := newClient(t, provider, &fakeReceiver{}).login()
	got := decode[chatBody](t, client.do(http.MethodGet, "/api/sessions/live/chat", ""))
	if len(got.Messages) != 2 || got.Messages[0].Plan || !got.Messages[1].Plan || !strings.Contains(got.Messages[1].HTML, "<h1>The plan</h1>") {
		t.Errorf("got %+v, want only the second message marked as the plan", got.Messages)
	}
}

func (f *fakeProvider) GetReply(_ context.Context, req providerService.GetReplyRequest) (providerService.GetReplyResponse, error) {
	f.replyRequest = req
	if f.isClosed {
		return providerService.GetReplyResponse{Prompt: "three", PromptedAt: sentAt, IsFinished: true}, f.err
	}
	return providerService.GetReplyResponse{Prompt: "three", PromptedAt: sentAt, Reply: "`done`", Updates: []string{"*working*"}, IsFinished: true, Status: "idle"}, f.err
}

type fakeReceiver struct {
	receiverService.Service
	prompt   receiverService.ExecutePromptRequest
	takeOver receiverService.TakeOverSessionRequest
	answer   receiverService.AnswerQuestionRequest
	calls    int
	err      error
	question receiverService.GetQuestionResponse
	asked    int
}

func (f *fakeReceiver) ExecutePrompt(_ context.Context, req receiverService.ExecutePromptRequest) (receiverService.ExecutePromptResponse, error) {
	f.prompt = req
	f.calls++
	return receiverService.ExecutePromptResponse{SentAt: sentAt, Response: "screen"}, f.err
}

func (f *fakeReceiver) TakeOverSession(_ context.Context, req receiverService.TakeOverSessionRequest) (receiverService.OpenSessionResponse, error) {
	f.takeOver = req
	f.calls++
	return receiverService.OpenSessionResponse{TmuxSession: "claude-live", IsAlreadyOpen: true}, f.err
}

func (f *fakeReceiver) GetQuestion(context.Context, receiverService.GetQuestionRequest) (receiverService.GetQuestionResponse, error) {
	f.asked++
	if f.question.WaitingFor != "" || f.err != nil {
		return f.question, f.err
	}
	return receiverService.GetQuestionResponse{IsWaiting: true, WaitingFor: "permission prompt", Question: receiverService.Question{
		ID: "q1", Plan: "# The plan", Text: "Do you want to proceed?", Options: []receiverService.QuestionOption{{Key: "1", Label: "Yes", Detail: "once"}},
	}}, f.err
}

func (f *fakeReceiver) AnswerQuestion(_ context.Context, req receiverService.AnswerQuestionRequest) error {
	f.answer = req
	f.calls++
	return f.err
}

type client struct {
	t       *testing.T
	server  *Server
	handler http.Handler
	cookies []*http.Cookie
	host    string
	origin  string
}

func newClient(t *testing.T, provider *fakeProvider, receiver *fakeReceiver) *client {
	t.Helper()
	server, err := New(Config{Provider: provider, Receiver: receiver, Key: testKey, Port: 7777})
	if err != nil {
		t.Fatalf("create server: %v", err)
	}
	server.SetPublicHost(publicHost)
	server.SetTranscriber(&fakeTranscriber{text: "hello from the phone"})
	return &client{t: t, server: server, handler: server.Handler(), host: publicHost, origin: "https://" + publicHost}
}

func (c *client) do(method, path, body string) *httptest.ResponseRecorder {
	c.t.Helper()
	return c.send(method, path, "application/json", body)
}

func (c *client) call(route protectedRoute) *httptest.ResponseRecorder {
	c.t.Helper()
	if route.contentType == "" {
		return c.do(route.method, route.path, route.body)
	}
	return c.send(route.method, route.path, route.contentType, route.body)
}

func (c *client) send(method, path, contentType, body string) *httptest.ResponseRecorder {
	c.t.Helper()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Host = c.host
	if method == http.MethodPost {
		request.Header.Set("Content-Type", contentType)
		if c.origin != "" {
			request.Header.Set("Origin", c.origin)
		}
	}
	for _, cookie := range c.cookies {
		request.AddCookie(cookie)
	}
	response := httptest.NewRecorder()
	c.handler.ServeHTTP(response, request)
	return response
}

func (c *client) login() *client {
	c.t.Helper()
	response := c.do(http.MethodPost, "/api/login", `{"key":"`+testKey+`"}`)
	if response.Code != http.StatusOK {
		c.t.Fatalf("login failed: %d %s", response.Code, response.Body)
	}
	c.cookies = response.Result().Cookies()
	return c
}

type protectedRoute struct{ method, path, body, contentType string }

var protectedRoutes = []protectedRoute{
	{method: http.MethodGet, path: "/api/sessions"},
	{method: http.MethodGet, path: "/api/features"},
	{method: http.MethodGet, path: "/api/sessions/live/chat"},
	{method: http.MethodGet, path: "/api/sessions/live/reply"},
	{method: http.MethodGet, path: "/api/sessions/live/question"},
	{method: http.MethodPost, path: "/api/sessions/live/open", body: `{}`},
	{method: http.MethodPost, path: "/api/sessions/live/prompts", body: `{"prompt":"hello"}`},
	{method: http.MethodPost, path: "/api/sessions/live/answer", body: `{"questionId":"q1","key":"1"}`},
	{method: http.MethodPost, path: "/api/transcriptions", body: testWAV, contentType: "audio/wav"},
}

func TestProtectedRoutes_AllowLoggedInClient(t *testing.T) {
	client := newClient(t, &fakeProvider{}, &fakeReceiver{}).login()
	for _, route := range protectedRoutes {
		if response := client.call(route); response.Code != http.StatusOK {
			t.Errorf("%s %s: got %d %s", route.method, route.path, response.Code, response.Body)
		}
	}
}

func TestProtectedRoutes_RefuseEveryoneElse(t *testing.T) {
	tests := []struct {
		name   string
		change func(c *client)
		want   int
	}{
		{"no cookie", func(c *client) { c.cookies = nil }, http.StatusUnauthorized},
		{"wrong cookie", func(c *client) { c.cookies[0].Value = "guess" }, http.StatusUnauthorized},
		{"key used as cookie", func(c *client) { c.cookies[0].Value = testKey }, http.StatusUnauthorized},
		{"empty cookie", func(c *client) { c.cookies[0].Value = "" }, http.StatusUnauthorized},
		{"unknown host", func(c *client) { c.host = "evil.example" }, http.StatusForbidden},
		{"another tunnel", func(c *client) { c.host = "other.trycloudflare.com" }, http.StatusForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			receiver := &fakeReceiver{}
			client := newClient(t, &fakeProvider{}, receiver).login()
			tt.change(client)
			for _, route := range protectedRoutes {
				response := client.call(route)
				if response.Code != tt.want {
					t.Errorf("%s %s: got %d, want %d", route.method, route.path, response.Code, tt.want)
				}
				if strings.Contains(response.Body.String(), "chat") {
					t.Errorf("%s %s: leaked %s", route.method, route.path, response.Body)
				}
			}
			if receiver.calls != 0 {
				t.Errorf("claude was reached %d times", receiver.calls)
			}
			if transcriber := client.server.transcriberOrNil().(*fakeTranscriber); transcriber.calls != 0 {
				t.Errorf("whisper was reached %d times", transcriber.calls)
			}
		})
	}
}

func TestChanges_NeedMatchingOriginAndJSON(t *testing.T) {
	receiver := &fakeReceiver{}
	client := newClient(t, &fakeProvider{}, receiver).login()
	for _, origin := range []string{"", "null", "https://evil.example", "http://" + publicHost, "https://" + publicHost + ".evil.example"} {
		client.origin = origin
		for _, route := range protectedRoutes {
			if route.method != http.MethodPost {
				continue
			}
			if response := client.call(route); response.Code != http.StatusForbidden {
				t.Errorf("origin %q %s: got %d, want 403", origin, route.path, response.Code)
			}
		}
	}

	request := httptest.NewRequest(http.MethodPost, "/api/sessions/live/prompts", strings.NewReader(`{"prompt":"hello"}`))
	request.Host = publicHost
	request.Header.Set("Origin", "https://"+publicHost)
	request.Header.Set("Content-Type", "text/plain")
	request.AddCookie(client.cookies[0])
	response := httptest.NewRecorder()
	client.handler.ServeHTTP(response, request)
	if response.Code != http.StatusUnsupportedMediaType {
		t.Errorf("plain text body: got %d, want 415", response.Code)
	}
	if receiver.calls != 0 {
		t.Errorf("claude was reached %d times", receiver.calls)
	}
}

func TestLogin(t *testing.T) {
	client := newClient(t, &fakeProvider{}, &fakeReceiver{})
	for _, body := range []string{`{"key":"wrong"}`, `{"key":""}`, `{}`, `{"key":"correct-key "}`} {
		response := client.do(http.MethodPost, "/api/login", body)
		if response.Code != http.StatusUnauthorized || len(response.Result().Cookies()) != 0 {
			t.Errorf("%s: got %d with %d cookies, want 401 with none", body, response.Code, len(response.Result().Cookies()))
		}
	}
	if response := client.do(http.MethodPost, "/api/login", `not json`); response.Code != http.StatusBadRequest {
		t.Errorf("invalid json: got %d, want 400", response.Code)
	}

	cookie := client.login().cookies[0]
	if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/" {
		t.Errorf("cookie is not protected: %+v", cookie)
	}
	if cookie.Value == testKey || len(cookie.Value) < 40 {
		t.Errorf("got weak cookie value %q", cookie.Value)
	}
}

func TestLogin_LocalAddress(t *testing.T) {
	client := newClient(t, &fakeProvider{}, &fakeReceiver{})
	client.host, client.origin = "localhost:7777", "http://localhost:7777"
	client.login()
}

func TestNew_RefusesEmptyKey(t *testing.T) {
	if _, err := New(Config{Provider: &fakeProvider{}, Receiver: &fakeReceiver{}, Port: 7777}); err == nil {
		t.Error("expected an error")
	}
}

func TestPages_ArePublicButEmpty(t *testing.T) {
	client := newClient(t, &fakeProvider{}, &fakeReceiver{})
	for path, contentType := range map[string]string{
		"/": "text/html", "/some-session": "text/html", "/assets/app.js": "javascript", "/assets/style.css": "text/css",
	} {
		response := client.do(http.MethodGet, path, "")
		if response.Code != http.StatusOK || !strings.Contains(response.Header().Get("Content-Type"), contentType) {
			t.Errorf("%s: got %d %q", path, response.Code, response.Header().Get("Content-Type"))
		}
		policy := response.Header().Get("Content-Security-Policy")
		if !strings.Contains(policy, "default-src 'none'") || strings.Contains(policy, "unsafe") {
			t.Errorf("%s: got weak content policy %q", path, policy)
		}
		for header, want := range map[string]string{"Referrer-Policy": "no-referrer", "X-Content-Type-Options": "nosniff", "X-Robots-Tag": "noindex"} {
			if got := response.Header().Get(header); got != want {
				t.Errorf("%s: got %s %q, want %q", path, header, got, want)
			}
		}
		if strings.Contains(response.Body.String(), "Live chat") {
			t.Errorf("%s: leaked session data", path)
		}
	}
	for _, path := range []string{"/assets/missing.js", "/a/b", "/api/unknown"} {
		if response := client.do(http.MethodGet, path, ""); response.Code == http.StatusOK {
			t.Errorf("%s: got 200", path)
		}
	}
}

func decode[T any](t *testing.T, response *httptest.ResponseRecorder) T {
	t.Helper()
	value, err := jsonUtils.FromStringToObject[T](response.Body.String())
	if err != nil {
		t.Fatalf("decode %s: %v", response.Body, err)
	}
	return value
}

func TestSessions(t *testing.T) {
	client := newClient(t, &fakeProvider{}, &fakeReceiver{}).login()
	response := client.do(http.MethodGet, "/api/sessions", "")
	got := decode[sessionsBody](t, response)
	want := []sessionBody{
		{ID: "live", Title: "Live chat", Directory: "/work/a", IsLive: true, Status: "waiting", WaitingFor: "permission prompt", Time: sentAt},
		{ID: "old", Title: "Old chat", Directory: "/work/b", Time: sentAt},
	}
	if len(got.Sessions) != 2 || got.Sessions[0] != want[0] || got.Sessions[1] != want[1] {
		t.Errorf("got %+v, want %+v", got.Sessions, want)
	}
	if cache := response.Header().Get("Cache-Control"); cache != "no-store" {
		t.Errorf("got cache header %q, want no-store", cache)
	}
}

func TestChat_RendersSafely(t *testing.T) {
	client := newClient(t, &fakeProvider{}, &fakeReceiver{}).login()
	got := decode[chatBody](t, client.do(http.MethodGet, "/api/sessions/live/chat", ""))
	if got.Total != 3 || len(got.Messages) != 3 {
		t.Fatalf("got %d of %d messages, want 3 of 3", len(got.Messages), got.Total)
	}
	if user := got.Messages[0]; user.Role != "user" || user.Text != "one <b>" || user.HTML != "" {
		t.Errorf("got user message %+v, want plain text only", user)
	}
	claude := got.Messages[1]
	if claude.Role != "claude" || claude.Text != "" || !strings.Contains(claude.HTML, "<strong>two</strong>") {
		t.Errorf("got claude message %+v, want rendered html", claude)
	}
	if !strings.Contains(claude.HTML, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Errorf("html written by claude is missing from %s", claude.HTML)
	}
	if strings.Contains(claude.HTML, "<script") || strings.Contains(claude.HTML, "javascript:") {
		t.Errorf("unsafe html: %s", claude.HTML)
	}

	limited := decode[chatBody](t, client.do(http.MethodGet, "/api/sessions/live/chat?limit=1", ""))
	if limited.Total != 3 || len(limited.Messages) != 1 || limited.Messages[0].Text != "three" {
		t.Errorf("got %+v, want only the newest message", limited)
	}
	for _, limit := range []string{"0", "-1", "x"} {
		if response := client.do(http.MethodGet, "/api/sessions/live/chat?limit="+limit, ""); response.Code != http.StatusBadRequest {
			t.Errorf("limit %q: got %d, want 400", limit, response.Code)
		}
	}
}

func TestPromptAndReply(t *testing.T) {
	provider, receiver := &fakeProvider{}, &fakeReceiver{}
	client := newClient(t, provider, receiver).login()

	sent := decode[promptSentBody](t, client.do(http.MethodPost, "/api/sessions/live/prompts", `{"prompt":"fix it","plan":true}`))
	if want := (receiverService.ExecutePromptRequest{SessionID: "live", Prompt: "fix it", IsPlanMode: true}); receiver.prompt != want {
		t.Errorf("got request %+v, want %+v", receiver.prompt, want)
	}
	if !sent.SentAt.Equal(sentAt) {
		t.Errorf("got sent time %v, want %v", sent.SentAt, sentAt)
	}

	reply := decode[replyBody](t, client.do(http.MethodGet, "/api/sessions/live/reply?sentAfter=2026-12-17T10:00:00.123Z", ""))
	if provider.replyRequest.SessionID != "live" || !provider.replyRequest.SentAfter.Equal(sentAt) {
		t.Errorf("got reply request %+v", provider.replyRequest)
	}
	if !reply.IsFinished || reply.Status != "idle" || !strings.Contains(reply.HTML, "<code>done</code>") || len(reply.Updates) != 1 || !strings.Contains(reply.Updates[0], "<em>working</em>") {
		t.Errorf("got reply %+v", reply)
	}
	if response := client.do(http.MethodGet, "/api/sessions/live/reply?sentAfter=yesterday", ""); response.Code != http.StatusBadRequest {
		t.Errorf("invalid time: got %d, want 400", response.Code)
	}
}

func TestReply_StartupScreen(t *testing.T) {
	tests := []struct {
		name       string
		question   receiverService.GetQuestionResponse
		err        error
		status     string
		waitingFor string
	}{
		{"startup screen open", receiverService.GetQuestionResponse{IsWaiting: true, WaitingFor: "startup screen"}, nil, "waiting", "startup screen"},
		{"claude closed", receiverService.GetQuestionResponse{WaitingFor: "-"}, nil, "", ""},
		{"chat not open here", receiverService.GetQuestionResponse{}, receiverService.ErrSessionNotFound, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			receiver := &fakeReceiver{question: tt.question, err: tt.err}
			client := newClient(t, &fakeProvider{isClosed: true}, receiver).login()
			response := client.do(http.MethodGet, "/api/sessions/live/reply", "")
			if response.Code != http.StatusOK {
				t.Fatalf("got %d %s, want 200", response.Code, response.Body)
			}
			reply := decode[replyBody](t, response)
			if reply.Status != tt.status || reply.WaitingFor != tt.waitingFor || receiver.asked != 1 {
				t.Errorf("got status %q waiting for %q after %d question reads, want %q %q after 1", reply.Status, reply.WaitingFor, receiver.asked, tt.status, tt.waitingFor)
			}
		})
	}
}

func TestReply_ListedChatDoesNotReadTheScreen(t *testing.T) {
	receiver := &fakeReceiver{}
	client := newClient(t, &fakeProvider{}, receiver).login()
	client.do(http.MethodGet, "/api/sessions/live/reply", "")
	if receiver.asked != 0 {
		t.Errorf("read the screen %d times, want 0", receiver.asked)
	}
}

func TestOpenQuestionAndAnswer(t *testing.T) {
	receiver := &fakeReceiver{}
	client := newClient(t, &fakeProvider{}, receiver).login()

	client.do(http.MethodPost, "/api/sessions/live/open", `{"interrupt":true}`)
	if want := (receiverService.TakeOverSessionRequest{SessionID: "live", IsInterruptAllowed: true}); receiver.takeOver != want {
		t.Errorf("got %+v, want %+v", receiver.takeOver, want)
	}

	question := decode[questionBody](t, client.do(http.MethodGet, "/api/sessions/live/question", ""))
	if !question.IsWaiting || question.ID != "q1" || question.Text != "Do you want to proceed?" || !strings.Contains(question.PlanHTML, "The plan</h1>") || len(question.Options) != 1 || question.Options[0] != (optionBody{Key: "1", Label: "Yes", Detail: "once"}) {
		t.Errorf("got question %+v", question)
	}

	client.do(http.MethodPost, "/api/sessions/live/answer", `{"questionId":"q1","key":"1"}`)
	if want := (receiverService.AnswerQuestionRequest{SessionID: "live", QuestionID: "q1", Key: "1"}); receiver.answer != want {
		t.Errorf("got %+v, want %+v", receiver.answer, want)
	}
}

func TestErrors(t *testing.T) {
	tests := []struct {
		err  error
		code string
		want int
	}{
		{receiverService.ErrSessionBusy, "busy", http.StatusConflict},
		{receiverService.ErrSessionNotInTmux, "not_open", http.StatusConflict},
		{receiverService.ErrSessionNotFound, "not_open", http.StatusConflict},
		{receiverService.ErrClaudeNotReady, "not_ready", http.StatusConflict},
		{receiverService.ErrQuestionChanged, "question_changed", http.StatusConflict},
		{receiverService.ErrPromptRequired, "prompt_required", http.StatusBadRequest},
		{receiverService.ErrOldSessionNotFound, "not_found", http.StatusNotFound},
		{errors.New("secret detail"), "internal", http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.code, func(t *testing.T) {
			client := newClient(t, &fakeProvider{}, &fakeReceiver{err: tt.err}).login()
			response := client.do(http.MethodPost, "/api/sessions/live/prompts", `{"prompt":"x"}`)
			got := decode[errorBody](t, response)
			if response.Code != tt.want || got.Error.Code != tt.code || got.Error.Message == "" {
				t.Errorf("got %d %+v, want %d %s", response.Code, got, tt.want, tt.code)
			}
			if strings.Contains(response.Body.String(), "secret") {
				t.Errorf("leaked details: %s", response.Body)
			}
		})
	}

	client := newClient(t, &fakeProvider{}, &fakeReceiver{}).login()
	if response := client.do(http.MethodGet, "/api/sessions/missing/chat", ""); response.Code != http.StatusNotFound {
		t.Errorf("missing chat: got %d, want 404", response.Code)
	}
	if response := client.do(http.MethodGet, "/api/sessions/a*b/chat", ""); response.Code != http.StatusBadRequest {
		t.Errorf("invalid id: got %d, want 400", response.Code)
	}
	large := `{"prompt":"` + strings.Repeat("x", 2<<20) + `"}`
	if response := client.do(http.MethodPost, "/api/sessions/live/prompts", large); response.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("large body: got %d, want 413", response.Code)
	}
}

func TestRender_ShowsHTMLAsText(t *testing.T) {
	server, err := New(Config{Key: testKey})
	if err != nil {
		t.Fatalf("create server: %v", err)
	}
	for text, want := range map[string]string{
		"<div onclick=\"x()\">\n<b>block</b>\n</div>\n\nafter": "&lt;div onclick=&quot;x()&quot;&gt;",
		"use <img src=x onerror=alert(1)> here":                "&lt;img src=x onerror=alert(1)&gt;",
		"<!-- note -->":                                        "&lt;!-- note --&gt;",
	} {
		got := server.render(text)
		if !strings.Contains(got, want) {
			t.Errorf("%q: got %s, want it to contain %s", text, got, want)
		}
		if strings.Contains(got, "<div") || strings.Contains(got, "<img") || strings.Contains(got, "<b>") {
			t.Errorf("%q: unsafe html %s", text, got)
		}
	}
}
