package handler

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// savedConn is one completed SMTP conversation captured by fakeSMTP.
type savedConn struct {
	auth  string
	from  string
	rcpts []string
	msg   []string
}

// fakeSMTP is a minimal in-process SMTP server (no TLS, no AUTH check). The
// client delegates through it so tests can inspect what was sent.
type fakeSMTP struct {
	addr       string
	failCmd    string // UPPERCASE command to reject with 550
	mu         sync.Mutex
	deliveries []*savedConn
}

func startFakeSMTP(t *testing.T) *fakeSMTP {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	f := &fakeSMTP{addr: ln.Addr().String()}
	go f.serve(ln)
	return f
}

func (f *fakeSMTP) serve(ln net.Listener) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		go f.handle(conn)
	}
}

func (f *fakeSMTP) setFail(cmd string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failCmd = cmd
}

func (f *fakeSMTP) takeFail(cmd string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.failCmd == cmd
}

func (f *fakeSMTP) last() *savedConn {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.deliveries) == 0 {
		return nil
	}
	return f.deliveries[len(f.deliveries)-1]
}

func (f *fakeSMTP) save(c *savedConn) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deliveries = append(f.deliveries, c)
}

func (f *fakeSMTP) handle(conn net.Conn) {
	defer conn.Close()
	r := bufio.NewReader(conn)
	w := bufio.NewWriter(conn)
	reply := func(code int, line string) {
		_, _ = fmt.Fprintf(w, "%d %s\r\n", code, line)
		_ = w.Flush()
	}
	reply(220, "fake ESMTP ready")

	c := &savedConn{}
	var data []string
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		cmd := strings.ToUpper(fields[0])
		if f.takeFail(cmd) {
			reply(550, "permanently denied by fake server")
			if cmd == "DATA" {
				return
			}
			continue
		}
		switch cmd {
		case "EHLO", "HELO":
			_, _ = w.WriteString("250-fake\r\n250 AUTH PLAIN LOGIN\r\n")
			_ = w.Flush()
		case "AUTH":
			// The Go SMTP client sends "AUTH PLAIN <base64>" on one line.
			if len(fields) >= 3 {
				if payload, err := base64.StdEncoding.DecodeString(fields[2]); err == nil {
					c.auth = string(payload)
				}
			}
			reply(235, "authenticated")
		case "MAIL":
			if len(fields) >= 2 {
				addr := strings.TrimPrefix(fields[1], "FROM:")
				c.from = strings.Trim(addr, "<>")
			}
			reply(250, "ok")
		case "RCPT":
			if len(fields) >= 2 {
				addr := strings.TrimPrefix(fields[1], "TO:")
				c.rcpts = append(c.rcpts, strings.Trim(addr, "<>"))
			}
			reply(250, "ok")
		case "DATA":
			reply(354, "end with .")
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				l = strings.TrimRight(l, "\r\n")
				if l == "." {
					break
				}
				if strings.HasPrefix(l, "..") {
					l = l[1:] // un-dot-stuffing
				}
				data = append(data, l)
			}
			c.msg = data
			f.save(c)
			reply(250, "queued")
		case "QUIT":
			reply(221, "bye")
			return
		default:
			reply(250, "ok")
		}
	}
}

func newTestServer(t *testing.T) (*Server, *fakeSMTP) {
	t.Helper()
	f := startFakeSMTP(t)
	_, port, err := net.SplitHostPort(f.addr)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{
		SMTPHost:    "127.0.0.1",
		SMTPPort:    port,
		SMTPUser:    "amapola@example.org",
		SMTPPass:    "app-password",
		DialTimeout: 5 * time.Second,
		Now: func() time.Time {
			return time.Date(2026, 12, 6, 10, 30, 0, 0, time.UTC)
		},
	}
	return s, f
}

func doPost(t *testing.T, s *Server, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	s.Handle(rr, req)
	return rr
}

func wantStatus(t *testing.T, rr *httptest.ResponseRecorder, want int) {
	t.Helper()
	if rr.Code != want {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
}

func TestSendMailSuccess(t *testing.T) {
	s, f := newTestServer(t)
	rr := doPost(t, s, `{
		"from": "amapola@example.org",
		"to": "alice@example.com",
		"subject": "Hello",
		"body": "Line1\nLine2"
	}`)
	wantStatus(t, rr, http.StatusOK)

	var resp map[string]string
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp["status"] != "ok" {
		t.Errorf("status body = %#v", resp)
	}

	d := f.last()
	if d == nil {
		t.Fatal("no SMTP delivery captured")
	}
	if d.from != "amapola@example.org" {
		t.Errorf("from = %q", d.from)
	}
	if len(d.rcpts) != 1 || d.rcpts[0] != "alice@example.com" {
		t.Errorf("rcpts = %#v", d.rcpts)
	}
	if d.auth != "\x00amapola@example.org\x00app-password" {
		t.Errorf("auth payload = %q", d.auth)
	}

	msg := strings.Join(d.msg, "\n")
	for _, want := range []string{
		"From: amapola@example.org",
		"To: alice@example.com",
		"Subject: Hello",
		"Date: Sun, 06 Dec 2026 10:30:00 +0000",
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=utf-8",
		"Line1",
		"Line2",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("message missing %q:\n%s", want, msg)
		}
	}
}

func TestSendMailToArray(t *testing.T) {
	s, f := newTestServer(t)
	rr := doPost(t, s, `{
		"from": "a@example.com",
		"to": ["alice@example.com", "bob@example.com"],
		"subject": "Multi",
		"body": "hi"
	}`)
	wantStatus(t, rr, http.StatusOK)

	d := f.last()
	if d == nil {
		t.Fatal("no SMTP delivery captured")
	}
	if len(d.rcpts) != 2 {
		t.Fatalf("rcpts = %#v", d.rcpts)
	}
	msg := strings.Join(d.msg, "\n")
	if !strings.Contains(msg, "To: alice@example.com, bob@example.com") {
		t.Errorf("To header not joined:\n%s", msg)
	}
}

func TestSendMailValidation(t *testing.T) {
	s, _ := newTestServer(t)

	cases := []struct {
		name, body, wantDetail string
	}{
		{"missing from", `{"to":"a@example.com","subject":"s","body":"b"}`, "from is required"},
		{"bad from", `{"from":"nope","to":"a@example.com","subject":"s","body":"b"}`, "not a valid email address"},
		{"from header injection", `{"from":"a@b.com\r\nBcc: evil@x.com","to":"a@example.com","subject":"s","body":"b"}`, "invalid line break"},
		{"missing to", `{"from":"a@b.com","subject":"s","body":"b"}`, "to is required"},
		{"empty to array", `{"from":"a@b.com","to":[],"subject":"s","body":"b"}`, "to is required"},
		{"empty to string", `{"from":"a@b.com","to":"   ","subject":"s","body":"b"}`, "to is required"},
		{"bad to", `{"from":"a@b.com","to":"nope","subject":"s","body":"b"}`, "not a valid email address"},
		{"missing subject", `{"from":"a@b.com","to":"c@d.com","body":"b"}`, "subject is required"},
		{"subject header injection", `{"from":"a@b.com","to":"c@d.com","subject":"s\r\nBcc: x@y.com","body":"b"}`, "invalid line break"},
		{"missing body", `{"from":"a@b.com","to":"c@d.com","subject":"s"}`, "body is required"},
		{"blank body", `{"from":"a@b.com","to":"c@d.com","subject":"s","body":" \n "}`, "body is required"},
		{"invalid json", `{`, "invalid JSON body"},
		{"unknown field", `{"from":"a@b.com","to":"c@d.com","subject":"s","body":"b","cc":"x@y.com"}`, "unknown field"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rr := doPost(t, s, tc.body)
			wantStatus(t, rr, http.StatusBadRequest)
			var e errorResponse
			if err := json.Unmarshal(rr.Body.Bytes(), &e); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if !strings.Contains(e.Detail, tc.wantDetail) {
				t.Errorf("detail = %q, want substring %q", e.Detail, tc.wantDetail)
			}
		})
	}
}

func TestSendMailBodyTooLarge(t *testing.T) {
	s, _ := newTestServer(t)
	big := `{"from":"a@b.com","to":"c@d.com","subject":"s","body":"` + strings.Repeat("x", 2<<20) + `"}`
	rr := doPost(t, s, big)
	wantStatus(t, rr, http.StatusBadRequest)
	if !strings.Contains(rr.Body.String(), "body too large") {
		t.Errorf("body = %s", rr.Body.String())
	}
}

func TestSendMailSMTPFailure(t *testing.T) {
	s, f := newTestServer(t)
	f.setFail("RCPT")
	rr := doPost(t, s, `{"from":"a@b.com","to":"c@d.com","subject":"s","body":"b"}`)
	wantStatus(t, rr, http.StatusBadGateway)
	var e errorResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &e); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if e.Error != "email not sent" {
		t.Errorf("error = %q", e.Error)
	}
}

func TestSendMailNotConfigured(t *testing.T) {
	f := startFakeSMTP(t)
	_, port, err := net.SplitHostPort(f.addr)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{SMTPHost: "127.0.0.1", SMTPPort: port} // no user/pass
	rr := doPost(t, s, `{"from":"a@b.com","to":"c@d.com","subject":"s","body":"b"}`)
	wantStatus(t, rr, http.StatusInternalServerError)
	if !strings.Contains(rr.Body.String(), "server not configured") {
		t.Errorf("body = %s", rr.Body.String())
	}
}

func TestHandleOptionsAndMethodNotAllowed(t *testing.T) {
	s, _ := newTestServer(t)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodOptions, "/", nil)
	s.Handle(rr, req)
	wantStatus(t, rr, http.StatusNoContent)
	if rr.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Errorf("CORS origin = %q", rr.Header().Get("Access-Control-Allow-Origin"))
	}

	rr = doPost(t, s, `{"from":"a@b.com","to":"c@d.com","subject":"s","body":"b"}`)
	wantStatus(t, rr, http.StatusOK)

	rr2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	s.Handle(rr2, req2)
	wantStatus(t, rr2, http.StatusMethodNotAllowed)
}

func TestHandleHealth(t *testing.T) {
	s, _ := newTestServer(t)
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	s.Handle(rr, req)
	wantStatus(t, rr, http.StatusOK)
	if !strings.Contains(rr.Body.String(), `"ok"`) {
		t.Errorf("body = %s", rr.Body.String())
	}
}

func TestEncodeSubject(t *testing.T) {
	if got := encodeSubject("Hello"); got != "Hello" {
		t.Errorf("ascii subject = %q", got)
	}
	enc := encodeSubject("Réunion 🍀")
	if !strings.Contains(enc, "=?utf-8?") || strings.Contains(enc, "\U0001f340") {
		t.Errorf("unicode subject not Q-encoded: %q", enc)
	}
}

func TestStringListUnmarshal(t *testing.T) {
	var single stringList
	if err := json.Unmarshal([]byte(`"a@example.com"`), &single); err != nil {
		t.Fatal(err)
	}
	if len(single) != 1 || single[0] != "a@example.com" {
		t.Errorf("single = %#v", single)
	}

	var many stringList
	if err := json.Unmarshal([]byte(`["a@example.com","b@example.com"]`), &many); err != nil {
		t.Fatal(err)
	}
	if len(many) != 2 || many[1] != "b@example.com" {
		t.Errorf("many = %#v", many)
	}

	var nilList stringList
	if err := json.Unmarshal([]byte(`null`), &nilList); err != nil {
		t.Fatal(err)
	}
	if nilList != nil {
		t.Errorf("null = %#v", nilList)
	}
}
