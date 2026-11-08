package httputil_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aleemkin/reka/internal/core/httpapi/httputil"
	"github.com/aleemkin/reka/internal/core/speech/audio"
)

func TestAudioProcessErrorsMapStatusAndHideDiagnostics(t *testing.T) {
	for _, item := range []struct {
		cause error
		want  int
	}{
		{audio.ErrAudioTooLarge, http.StatusRequestEntityTooLarge},
		{audio.ErrAudioTooLong, http.StatusRequestEntityTooLarge},
		{audio.ErrEmptyAudio, http.StatusBadRequest},
		{audio.ErrUnsupportedAudioFormat, http.StatusBadRequest},
		{context.DeadlineExceeded, http.StatusRequestTimeout},
		{errors.New("provider rejected request"), http.StatusInternalServerError},
	} {
		rec := httptest.NewRecorder()
		httputil.AudioProcessError(rec, fmt.Errorf("private diagnostic: %w", item.cause))
		if rec.Code != item.want || strings.Contains(rec.Body.String(), "private diagnostic") || strings.Contains(rec.Body.String(), "provider rejected") {
			t.Fatalf("unsafe audio failure: %d %s", rec.Code, rec.Body.String())
		}
	}
}
