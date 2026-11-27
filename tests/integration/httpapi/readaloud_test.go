package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aleemkin/reka/internal/testkit"
)

func TestReadAloudUsesAuthorizedQuestionAndAccountVoice(t *testing.T) {
	type speechRequest struct{ voice, text, account string }
	requests := make(chan speechRequest, 2)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/tts" || r.ParseForm() != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		requests <- speechRequest{r.PostForm.Get("voice"), r.PostForm.Get("text"), r.Header.Get("X-Reka-Account")}
		_, _ = w.Write([]byte("wave"))
	}))
	defer upstream.Close()

	f := newHTTPFixture(t, httpOptions{ttsURL: upstream.URL})
	f.json(t, "PATCH", "/api/v1/me/speech-settings", map[string]string{"voice_id": "mary"}, nil)
	f.json(t, "POST", "/api/v1/vaults", map[string]string{"vault_id": "speech", "name": "Practice"}, nil)
	graph := testkit.NewLearning(t, f.repositories.DB()).InVault("speech").BuildAttempt()
	path := "/api/v1/attempts/" + graph.Attempt.ID + "/speech"
	body := []byte(`{"kind":"question"}`)
	_, other, err := f.authService.CreateUserWithToken(f.ctx, "other-speech@local", "Other", "test")
	testkit.RequireNoError(t, err)
	if denied := requestWithToken(f.router, "POST", path, body, other); denied.Code != http.StatusNotFound || len(requests) != 0 {
		t.Fatalf("foreign read-aloud: status=%d dispatches=%d", denied.Code, len(requests))
	}
	response := f.doRequest("POST", path, body, true)
	if response.Code != http.StatusOK || !response.Flushed || response.Header().Get("Cache-Control") != "no-store, no-transform" {
		t.Fatalf("read-aloud: %d %s", response.Code, response.Body)
	}
	decoder := json.NewDecoder(response.Body)
	var frame struct {
		Revision string
		Audio    []byte
		Done     bool
	}
	for range 3 {
		testkit.RequireNoError(t, decoder.Decode(&frame))
	}
	if frame.Revision == "" || string(frame.Audio) != "wave" || !frame.Done {
		t.Fatalf("invalid stream: %+v", frame)
	}
	select {
	case sent := <-requests:
		if sent != (speechRequest{"mary", graph.QuestionVersion.QuestionText, f.userID}) {
			t.Fatalf("unexpected dispatch: %+v", sent)
		}
	default:
		t.Fatal("TTS received no request")
	}
}
