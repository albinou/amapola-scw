// Package handler implements the amapola-sendmail Serverless Function: it
// sends one email through regular SMTP (Gmail) and returns 200 when the mail
// server accepted it.
//
// The function is private: Data Orchestrator calls authenticate automatically
// via the platform, while direct HTTP callers must present a Scaleway IAM
// token (X-Auth-Token). Gmail credentials are read from the SMTP_USER /
// SMTP_PASSWORD environment variables; SMTP_PASSWORD is injected as a
// Scaleway secret environment variable in infra/main.tf.
package handler

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"mime"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"os"
	"strings"
	"time"
)

const (
	defaultSMTPHost    = "smtp.gmail.com"
	defaultSMTPPort    = "587"
	defaultSMTPTimeout = 15 * time.Second
	maxBodyBytes       = 1 << 20 // 1 MiB request body

	allowedMethods = "POST, GET, OPTIONS"
)

// Server holds the SMTP configuration for the function.
type Server struct {
	SMTPHost    string
	SMTPPort    string
	SMTPUser    string
	SMTPPass    string
	DialTimeout time.Duration
	Now         func() time.Time
}

// NewServer builds a Server from environment variables.
func NewServer() *Server {
	timeout := defaultSMTPTimeout
	if v := os.Getenv("SMTP_TIMEOUT"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			log.Printf("invalid SMTP_TIMEOUT %q, using %s", v, defaultSMTPTimeout)
		} else {
			timeout = d
		}
	}
	return &Server{
		SMTPHost:    envOr("SMTP_HOST", defaultSMTPHost),
		SMTPPort:    envOr("SMTP_PORT", defaultSMTPPort),
		SMTPUser:    os.Getenv("SMTP_USER"),
		SMTPPass:    os.Getenv("SMTP_PASSWORD"),
		DialTimeout: timeout,
		Now:         time.Now,
	}
}

var defaultServer = NewServer()

// Handle is the Scaleway Functions entrypoint.
func Handle(w http.ResponseWriter, r *http.Request) {
	defaultServer.Handle(w, r)
}

// Handle serves one HTTP request.
func (s *Server) Handle(w http.ResponseWriter, r *http.Request) {
	setCORS(w)

	if r.Method == http.MethodOptions {
		w.Header().Set("Allow", allowedMethods)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method == http.MethodGet && isHealthPath(r.URL.Path) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", allowedMethods)
		writeError(w, http.StatusMethodNotAllowed, "method not allowed", "")
		return
	}

	msg, err := decodeRequest(w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid request", err.Error())
		return
	}

	if err := s.sendEmail(r.Context(), msg); err != nil {
		if errors.Is(err, errNotConfigured) {
			log.Printf("%v", err)
			writeError(w, http.StatusInternalServerError, "server not configured", "")
			return
		}
		log.Printf("email rejected: %v", err)
		writeError(w, http.StatusBadGateway, "email not sent", "")
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Server) timeout() time.Duration {
	if s.DialTimeout <= 0 {
		return defaultSMTPTimeout
	}
	return s.DialTimeout
}

// message is a validated, canonical email as sent over SMTP.
type message struct {
	from    string
	to      []string
	subject string
	body    string
}

// sendRequest is the JSON body accepted by POST /. `to` accepts either a
// single address or an array of addresses.
type sendRequest struct {
	From    string     `json:"from"`
	To      stringList `json:"to"`
	Subject string     `json:"subject"`
	Body    string     `json:"body"`
}

// stringList accepts a JSON string or an array of strings.
type stringList []string

func (s *stringList) UnmarshalJSON(b []byte) error {
	switch {
	case len(b) == 0 || string(b) == "null":
		return nil // stays nil; validation reports a missing recipient
	case b[0] == '"':
		var one string
		if err := json.Unmarshal(b, &one); err != nil {
			return err
		}
		*s = stringList{one}
	default:
		var many []string
		if err := json.Unmarshal(b, &many); err != nil {
			return err
		}
		*s = stringList(many)
	}
	return nil
}

func decodeRequest(w http.ResponseWriter, r *http.Request) (message, error) {
	var raw sendRequest
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&raw); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return message{}, fmt.Errorf("body too large (max %d bytes)", maxBodyBytes)
		}
		return message{}, fmt.Errorf("invalid JSON body: %v", err)
	}
	return parseRequest(raw)
}

func parseRequest(raw sendRequest) (message, error) {
	from, err := canonicalAddress(raw.From)
	if err != nil {
		return message{}, fmt.Errorf("from %q: %v", raw.From, err)
	}
	if from == "" {
		return message{}, errors.New("from is required")
	}
	if len(raw.To) == 0 {
		return message{}, errors.New("to is required")
	}
	to := make([]string, 0, len(raw.To))
	for _, rcpt := range raw.To {
		addr, err := canonicalAddress(rcpt)
		if err != nil {
			return message{}, fmt.Errorf("to %q: %v", rcpt, err)
		}
		if addr == "" {
			return message{}, errors.New("to is required")
		}
		to = append(to, addr)
	}
	subject := strings.TrimSpace(raw.Subject)
	if subject == "" {
		return message{}, errors.New("subject is required")
	}
	if strings.ContainsAny(subject, "\r\n") {
		return message{}, errors.New("subject contains an invalid line break")
	}
	if strings.TrimSpace(raw.Body) == "" {
		return message{}, errors.New("body is required")
	}
	return message{from: from, to: to, subject: subject, body: raw.Body}, nil
}

// canonicalAddress returns the bare address (e.g. "a@example.com") parsed from
// v, rejecting the line breaks used for SMTP header injection.
func canonicalAddress(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", nil
	}
	if strings.ContainsAny(v, "\r\n") {
		return "", errors.New("address contains an invalid line break")
	}
	parsed, err := mail.ParseAddress(v)
	if err != nil {
		return "", errors.New("not a valid email address")
	}
	return parsed.Address, nil
}

var errNotConfigured = errors.New("SMTP_USER and SMTP_PASSWORD are not configured")

func (s *Server) sendEmail(ctx context.Context, msg message) error {
	if s.SMTPUser == "" || s.SMTPPass == "" {
		return fmt.Errorf("%w", errNotConfigured)
	}

	host := s.SMTPHost
	port := s.SMTPPort
	if port == "" {
		port = defaultSMTPPort
	}
	addr := net.JoinHostPort(host, port)
	timeout := s.timeout()

	d := net.Dialer{Timeout: timeout}
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("dial %s: %w", addr, err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(timeout)); err != nil {
		return fmt.Errorf("set deadline: %w", err)
	}

	client, err := smtp.NewClient(conn, host)
	if err != nil {
		return fmt.Errorf("smtp handshake: %w", err)
	}
	defer client.Close()

	if ok, _ := client.Extension("STARTTLS"); ok {
		if err := client.StartTLS(&tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}); err != nil {
			return fmt.Errorf("starttls: %w", err)
		}
	}

	// PlainAuth refuses to send credentials on a plain connection, so the
	// password only ever travels inside the TLS/STARTTLS channel.
	auth := smtp.PlainAuth("", s.SMTPUser, s.SMTPPass, host)
	if err := client.Auth(auth); err != nil {
		return fmt.Errorf("auth: %w", err)
	}
	if err := client.Mail(msg.from); err != nil {
		return fmt.Errorf("mail from: %w", err)
	}
	for _, rcpt := range msg.to {
		if err := client.Rcpt(rcpt); err != nil {
			return fmt.Errorf("rcpt to %s: %w", rcpt, err)
		}
	}

	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("data: %w", err)
	}
	if _, err := w.Write(buildMessage(s.now(), host, msg)); err != nil {
		return fmt.Errorf("write message: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("finish data: %w", err)
	}
	if err := client.Quit(); err != nil {
		return fmt.Errorf("quit: %w", err)
	}
	return nil
}

// buildMessage renders a minimal RFC 5322 text/plain message with UTF-8 body.
func buildMessage(now time.Time, host string, msg message) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "From: %s\r\n", msg.from)
	fmt.Fprintf(&b, "To: %s\r\n", strings.Join(msg.to, ", "))
	fmt.Fprintf(&b, "Subject: %s\r\n", encodeSubject(msg.subject))
	fmt.Fprintf(&b, "Date: %s\r\n", now.UTC().Format(time.RFC1123Z))
	fmt.Fprintf(&b, "Message-ID: %s\r\n", newMessageID(now, host))
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=utf-8\r\n")
	b.WriteString("Content-Transfer-Encoding: 8bit\r\n")
	b.WriteString("\r\n")
	b.WriteString(normalizeBody(msg.body))
	return []byte(b.String())
}

// normalizeBody converts any line ending to CRLF and guarantees a trailing
// CRLF, as required by the DATA command.
func normalizeBody(body string) string {
	body = strings.ReplaceAll(body, "\r\n", "\n")
	body = strings.ReplaceAll(body, "\r", "\n")
	body = strings.ReplaceAll(body, "\n", "\r\n")
	if !strings.HasSuffix(body, "\r\n") {
		body += "\r\n"
	}
	return body
}

// encodeSubject keeps ASCII subjects readable and RFC 2047-encodes anything
// with non-ASCII characters so UTF-8 subjects survive the header.
func encodeSubject(subject string) string {
	if !hasNonASCII(subject) {
		return subject
	}
	return mime.QEncoding.Encode("utf-8", subject)
}

func hasNonASCII(s string) bool {
	for _, r := range s {
		if r > 0x7f {
			return true
		}
	}
	return false
}

func newMessageID(now time.Time, host string) string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		log.Printf("crypto/rand: %v", err)
	}
	if host == "" {
		host = "amapola"
	}
	return fmt.Sprintf("<%d.%x@%s>", now.UnixNano(), b[:], host)
}

func isHealthPath(p string) bool {
	switch strings.Trim(p, "/") {
	case "health", "healthz":
		return true
	}
	return false
}

type errorResponse struct {
	Error  string `json:"error"`
	Detail string `json:"detail,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("write response: %v", err)
	}
}

func writeError(w http.ResponseWriter, status int, msg, detail string) {
	writeJSON(w, status, errorResponse{Error: msg, Detail: detail})
}

func setCORS(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", allowedMethods)
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Auth-Token")
	w.Header().Set("X-Content-Type-Options", "nosniff")
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
