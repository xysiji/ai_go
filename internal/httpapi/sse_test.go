package httpapi

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSSEEncoderSendsJSONFrameAndFlushes(t *testing.T) {
	recorder := httptest.NewRecorder()
	encoder, err := NewSSEEncoder(recorder)
	if err != nil {
		t.Fatalf("NewSSEEncoder() error = %v", err)
	}

	encoder.Start()
	err = encoder.Send("delta", struct {
		Content string `json:"content"`
	}{Content: "你好\n**Go**"})
	if err != nil {
		t.Fatalf("Send() error = %v", err)
	}

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
	if got := recorder.Header().Get("Content-Type"); got != "text/event-stream; charset=utf-8" {
		t.Fatalf("Content-Type = %q", got)
	}
	if !recorder.Flushed {
		t.Fatal("response was not flushed")
	}

	want := "event: delta\ndata: {\"content\":\"你好\\n**Go**\"}\n\n"
	if got := recorder.Body.String(); got != want {
		t.Fatalf("body = %q, want %q", got, want)
	}
}

func TestSSEEncoderRejectsInvalidEventName(t *testing.T) {
	encoder, err := NewSSEEncoder(httptest.NewRecorder())
	if err != nil {
		t.Fatalf("NewSSEEncoder() error = %v", err)
	}

	if err := encoder.Send("delta\nevent: injected", struct{}{}); !errors.Is(err, ErrInvalidEventName) {
		t.Fatalf("Send() error = %v, want ErrInvalidEventName", err)
	}
}

func TestSSEEncoderReturnsMarshalErrorBeforeWriting(t *testing.T) {
	recorder := httptest.NewRecorder()
	encoder, err := NewSSEEncoder(recorder)
	if err != nil {
		t.Fatalf("NewSSEEncoder() error = %v", err)
	}

	if err := encoder.Send("delta", make(chan int)); err == nil || !strings.Contains(err.Error(), "marshal") {
		t.Fatalf("Send() error = %v, want marshal error", err)
	}
	if recorder.Body.Len() != 0 {
		t.Fatalf("body length = %d, want 0", recorder.Body.Len())
	}
}

func TestSSEEncoderReturnsWriteError(t *testing.T) {
	writer := &failingStreamWriter{writeErr: errors.New("connection closed")}
	encoder, err := NewSSEEncoder(writer)
	if err != nil {
		t.Fatalf("NewSSEEncoder() error = %v", err)
	}

	if err := encoder.Send("delta", struct{}{}); err == nil || !strings.Contains(err.Error(), "write SSE frame") {
		t.Fatalf("Send() error = %v, want write error", err)
	}
}

func TestNewSSEEncoderRejectsWriterWithoutFlusher(t *testing.T) {
	if _, err := NewSSEEncoder(&plainResponseWriter{}); !errors.Is(err, ErrStreamingUnsupported) {
		t.Fatalf("NewSSEEncoder() error = %v, want ErrStreamingUnsupported", err)
	}
}

type plainResponseWriter struct {
	header http.Header
}

func (w *plainResponseWriter) Header() http.Header {
	if w.header == nil {
		w.header = make(http.Header)
	}
	return w.header
}

func (*plainResponseWriter) Write(data []byte) (int, error) {
	return len(data), nil
}

func (*plainResponseWriter) WriteHeader(int) {}

type failingStreamWriter struct {
	plainResponseWriter
	writeErr error
}

func (w *failingStreamWriter) Write([]byte) (int, error) {
	return 0, w.writeErr
}

func (*failingStreamWriter) Flush() {}
