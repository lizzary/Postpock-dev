package connector

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"strconv"
	"sync"

	pw "github.com/mxschmitt/playwright-go"
)

// Chromium pauses navigation as soon as the headers arrive, before following
// redirects, rendering a document or starting its own download. A dedicated
// page keeps the interception local to this file. No bytes pass through JS.
func browserResponse(page pw.Page, req *http.Request) (*http.Response, error) {
	tab, err := page.Context().NewPage()
	if err != nil {
		return nil, ErrNetwork
	}
	closeTab := sync.OnceFunc(func() { _ = tab.Close() })
	stop := context.AfterFunc(req.Context(), closeTab)
	body := &browserStream{close: func() { stop(); closeTab() }}
	ok := false
	defer func() {
		if !ok {
			body.Close()
		}
	}()
	session, err := tab.Context().NewCDPSession(tab)
	if err != nil {
		return nil, ErrNetwork
	}
	body.session = session
	headers := map[string]string{"Accept-Encoding": "identity"}
	if value := req.Header.Get("Range"); value != "" {
		headers["Range"] = value
	}
	if err = tab.SetExtraHTTPHeaders(headers); err != nil {
		return nil, ErrNetwork
	}
	patterns := []map[string]string{{"resourceType": "Document", "requestStage": "Response"}}
	if _, err = session.Send("Fetch.enable", map[string]any{"patterns": patterns}); err != nil {
		return nil, ErrNetwork
	}
	paused := make(chan map[string]any, 1)
	session.On("Fetch.requestPaused", func(e map[string]any) {
		select {
		case paused <- e:
		default:
		}
	})
	// navigate waits until the response is released or the tab closes.
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = session.Send("Page.navigate", map[string]any{"url": req.URL.String(), "referrer": req.Referer()})
	}()
	var event map[string]any
	select {
	case <-req.Context().Done():
		return nil, ErrNetwork
	case <-done:
		return nil, ErrNetwork
	case event = <-paused:
	}
	status, _ := event["responseStatusCode"].(float64)
	raw, _ := event["responseHeaders"].([]any)
	h := make(http.Header)
	for _, item := range raw {
		entry, _ := item.(map[string]any)
		name, _ := entry["name"].(string)
		value, _ := entry["value"].(string)
		h.Add(name, value)
	}
	length := int64(-1)
	if size, err := strconv.ParseInt(h.Get("Content-Length"), 10, 64); err == nil {
		length = size
	}
	if status == 200 || status == 206 {
		v, err := session.Send("Fetch.takeResponseBodyAsStream", map[string]any{"requestId": event["requestId"]})
		result, _ := v.(map[string]any)
		body.handle, _ = result["stream"].(string)
		if err != nil || body.handle == "" {
			return nil, ErrNetwork
		}
	}
	ok = true
	return &http.Response{StatusCode: int(status), Header: h, ContentLength: length, Body: body}, nil
}

type browserStream struct {
	session pw.CDPSession
	handle  string
	close   func()
}

func (s *browserStream) Read(p []byte) (int, error) {
	v, err := s.session.Send("IO.read", map[string]any{"handle": s.handle, "size": len(p)})
	if err != nil {
		return 0, ErrNetwork
	}
	chunk, _ := v.(map[string]any)
	data, ok := chunk["data"].(string)
	if !ok {
		return 0, ErrNetwork
	}
	var n int
	if chunk["base64Encoded"] == true {
		decoded, err := base64.StdEncoding.DecodeString(data)
		if err != nil || len(decoded) > len(p) {
			return 0, ErrNetwork
		}
		n = copy(p, decoded)
	} else {
		if len(data) > len(p) {
			return 0, ErrNetwork
		}
		n = copy(p, data)
	}
	if chunk["eof"] == true {
		return n, io.EOF
	}
	return n, nil
}

func (s *browserStream) Close() error {
	if s.handle != "" {
		_, _ = s.session.Send("IO.close", map[string]any{"handle": s.handle})
	}
	s.close()
	return nil
}
