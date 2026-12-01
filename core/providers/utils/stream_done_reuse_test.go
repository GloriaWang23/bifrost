package utils

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/maximhq/bifrost/core/schemas"
	"github.com/valyala/fasthttp"
)

// readSSEUntilDone mirrors the provider read loops: read data lines until the SSE
// reader reports io.EOF, then mark the body exhausted the way openai.go does when
// the stream did not end on a heartbeat comment.
func readSSEUntilDone(t *testing.T, ctx *schemas.BifrostContext, resp *fasthttp.Response) []string {
	t.Helper()
	sse := GetSSEDataReader(ctx, resp.BodyStream())
	var lines []string
	for {
		data, err := sse.ReadDataLine()
		if err != nil {
			if !errors.Is(err, io.EOF) {
				t.Fatalf("read data line: %v", err)
			}
			ctx.SetValue(schemas.BifrostContextKeyStreamBodyExhausted, true)
			return lines
		}
		lines = append(lines, string(data))
	}
}

// An OpenAI-style stream ends with "data: [DONE]" and then the terminating
// zero-length chunk. The reader stops at [DONE]; the connection must still go
// back to the pool so the next streamed request does not pay a new TCP and TLS
// handshake.
func TestStreamEndingOnDoneMarkerReturnsConnToPool(t *testing.T) {
	srv := newScriptedServer(t, func(conn net.Conn, br *bufio.Reader) {
		for readRequest(br) {
			writeAll(t, conn, "HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\nTransfer-Encoding: chunked\r\n\r\n")
			writeAll(t, conn, "9\r\ndata: a\n\n\r\n")
			writeAll(t, conn, "e\r\ndata: [DONE]\n\n\r\n")
			// Real upstreams flush the terminating chunk as a separate packet shortly after [DONE].
			time.Sleep(50 * time.Millisecond)
			writeAll(t, conn, "0\r\n\r\n")
		}
	})
	client := BuildStreamingClient(srv.client(5 * time.Second))

	for i := 1; i <= 3; i++ {
		ctx := schemas.NewBifrostContext(context.Background(), time.Time{})
		req, resp := streamGet(t, client, "GET")
		if resp.StatusCode() != 200 {
			t.Fatalf("request %d: status %d", i, resp.StatusCode())
		}
		if got := readSSEUntilDone(t, ctx, resp); len(got) != 1 || got[0] != "a" {
			t.Fatalf("request %d: data lines = %q", i, got)
		}
		ReleaseStreamingResponse(ctx, resp)
		fasthttp.ReleaseRequest(req)
	}
	if got := srv.accepted.Load(); got != 1 {
		t.Fatalf("connections accepted = %d, want 1 (a stream that ended on [DONE] must be returned to the pool)", got)
	}
}

// When the upstream sends [DONE] but never finishes the chunked body, release must
// not block: it gives up after a short bound and closes the connection instead of
// pooling a half-read socket.
func TestStreamEndingOnDoneWithoutTerminatorDoesNotBlockRelease(t *testing.T) {
	srv := newScriptedServer(t, func(conn net.Conn, br *bufio.Reader) {
		for readRequest(br) {
			writeAll(t, conn, "HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\nTransfer-Encoding: chunked\r\n\r\n")
			writeAll(t, conn, "e\r\ndata: [DONE]\n\n\r\n")
			time.Sleep(3 * time.Second) // never sends the terminating chunk in time
		}
	})
	client := BuildStreamingClient(srv.client(5 * time.Second))

	ctx := schemas.NewBifrostContext(context.Background(), time.Time{})
	req, resp := streamGet(t, client, "GET")
	readSSEUntilDone(t, ctx, resp)
	start := time.Now()
	ReleaseStreamingResponse(ctx, resp)
	if took := time.Since(start); took > time.Second {
		t.Fatalf("ReleaseStreamingResponse took %v, want a short bounded drain", took)
	}
	fasthttp.ReleaseRequest(req)
}
