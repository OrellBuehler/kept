package notifications

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

type fakeSMTP struct {
	implicit, starttls bool
	auth               string
	refuse             string
	certificate        tls.Certificate

	commands []string
	data     string
	done     chan struct{}
}

func (f *fakeSMTP) serve(conn net.Conn) {
	defer close(f.done)
	defer func() { _ = conn.Close() }()
	config := &tls.Config{Certificates: []tls.Certificate{f.certificate}}
	if f.implicit {
		conn = tls.Server(conn, config)
	}
	r := bufio.NewReader(conn)
	say := func(s string) { _, _ = conn.Write([]byte(s + "\r\n")) }
	say("220 fake ready")
	secured, logins := f.implicit, 0
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		f.commands = append(f.commands, line)
		verb := strings.ToUpper(strings.Fields(line + " x")[0])
		switch {
		case f.refuse != "" && strings.HasPrefix(line, f.refuse):
			say("550 no")
		case verb == "EHLO":
			say("250-fake")
			if f.starttls && !secured {
				say("250-STARTTLS")
			}
			if f.auth != "" {
				say("250-AUTH " + f.auth)
			}
			say("250 8BITMIME")
		case verb == "STARTTLS":
			say("220 go")
			conn = tls.Server(conn, config)
			r, secured = bufio.NewReader(conn), true
		case line == "AUTH LOGIN":
			say("334 VXNlcm5hbWU6")
			logins = 2
		case logins > 0:
			if logins--; logins > 0 {
				say("334 UGFzc3dvcmQ6")
			} else {
				say("235 ok")
			}
		case verb == "AUTH":
			say("235 ok")
		case verb == "DATA":
			say("354 go on")
			for {
				l, err := r.ReadString('\n')
				if err != nil || l == ".\r\n" {
					break
				}
				f.data += l
			}
			say("250 queued")
		case verb == "QUIT":
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

func (f *fakeSMTP) start(t *testing.T) SMTPConfig {
	t.Helper()
	// The certificate of a test server is valid for 127.0.0.1.
	s := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(s.Close)
	f.certificate, f.done = s.TLS.Certificates[0], make(chan struct{})
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		if conn, err := l.Accept(); err == nil {
			f.serve(conn)
		}
	}()
	port, _ := strconv.Atoi(l.Addr().String()[strings.LastIndexByte(l.Addr().String(), ':')+1:])
	roots := x509.NewCertPool()
	roots.AddCert(s.Certificate())
	return SMTPConfig{Host: "127.0.0.1", Port: port, Secure: f.implicit, From: "Kept <kept@example.org>", roots: roots}
}

func TestSMTP(t *testing.T) {
	user, password := "mailer", "secret"
	for name, c := range map[string]struct {
		server fakeSMTP
		login  []string
	}{
		"plain without auth": {fakeSMTP{}, nil},
		"starttls and PLAIN": {fakeSMTP{starttls: true, auth: "LOGIN PLAIN"}, []string{"AUTH PLAIN AG1haWxlcgBzZWNyZXQ="}},
		"implicit and LOGIN": {fakeSMTP{implicit: true, auth: "LOGIN"}, []string{"AUTH LOGIN", "bWFpbGVy", "c2VjcmV0"}},
	} {
		t.Run(name, func(t *testing.T) {
			f := c.server
			config := f.start(t)
			config.User, config.Password = &user, &password
			if err := sendEmail(context.Background(), config, "you@example.com", Message{"Bill overdue", ".hidden\nsecond"}); err != nil {
				t.Fatal(err)
			}
			<-f.done
			all := strings.Join(f.commands, "\n")
			want := append(c.login, "MAIL FROM:<kept@example.org>", "RCPT TO:<you@example.com>", "DATA", "QUIT")
			if !strings.HasSuffix(all, strings.Join(want, "\n")) || strings.Contains(all, "STARTTLS") != f.starttls {
				t.Errorf("commands:\n%s", all)
			}
			if !strings.Contains(f.data, "Subject: Bill overdue\r\n") || !strings.HasSuffix(f.data, "\r\n\r\n..hidden\r\nsecond\r\n") {
				t.Errorf("data: %q", f.data)
			}
		})
	}
}

func TestSMTPFailures(t *testing.T) {
	user := "mailer"
	for _, c := range []struct{ refuse, code, reason string }{
		{"AUTH", "smtp_auth", "The mail server rejected the login."},
		{"MAIL", "smtp_envelope", "The mail server refused the address."},
		{"RCPT", "smtp_envelope", "The mail server refused the address."},
		{"STARTTLS", "smtp_ETLS", "The mail server could not be reached or refused the message."},
	} {
		f := fakeSMTP{auth: "PLAIN", starttls: true, refuse: c.refuse}
		config := f.start(t)
		config.User = &user
		failed := ChannelFailure(sendEmail(context.Background(), config, "you@example.com", TestMessage))
		if failed == nil || failed.Code != c.code || failed.Reason != c.reason {
			t.Errorf("%s: %+v", c.refuse, failed)
		}
	}
	untrusted := fakeSMTP{starttls: true}
	config := untrusted.start(t)
	config.roots = nil
	if failed := ChannelFailure(sendEmail(context.Background(), config, "you@example.com", TestMessage)); failed == nil || failed.Code != "smtp_ETLS" {
		t.Errorf("%+v", failed)
	}
}

func TestSMTPSilentServer(t *testing.T) {
	defer func(d time.Duration) { smtpTimeout = d }(smtpTimeout)
	smtpTimeout = 100 * time.Millisecond
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	config := SMTPConfig{Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, From: "kept@example.org"}
	if failed := ChannelFailure(sendEmail(context.Background(), config, "you@example.com", TestMessage)); failed == nil || failed.Code != "smtp_ETIMEDOUT" {
		t.Errorf("%+v", failed)
	}
}
