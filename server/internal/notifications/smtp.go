package notifications

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/OrellBuehler/kept/server/internal/js"
)

type SMTPConfig struct {
	Host string `json:"host"`
	Port int    `json:"port"`
	// Secure is implicit TLS (usually port 465); otherwise STARTTLS is used when offered.
	Secure   bool    `json:"secure"`
	User     *string `json:"user"`
	Password *string `json:"password"`
	From     string  `json:"from"`

	roots *x509.CertPool
}

// ReadSMTPConfig reads the environment; the email channel is off (nil) unless
// KEPT_SMTP_HOST and KEPT_SMTP_FROM are set. Invalid values are an error.
func ReadSMTPConfig(env func(string) string) (*SMTPConfig, error) {
	var problems []string
	short := func(name string, min int) {
		problems = append(problems, fmt.Sprintf("%s: Too small: expected string to have >=%d characters", name, min))
	}
	trimmed := func(name string, min int) string {
		raw := env(name)
		v := js.Trim(raw)
		if raw != "" && js.Len(v) < min {
			short(name, min)
		}
		return v
	}
	host := trimmed("KEPT_SMTP_HOST", 1)
	port := 587
	if raw := env("KEPT_SMTP_PORT"); raw != "" {
		n, err := strconv.ParseFloat(js.Trim(raw), 64)
		if js.Trim(raw) == "" {
			n, err = 0, nil
		}
		switch {
		case err != nil || math.IsNaN(n):
			problems = append(problems, "KEPT_SMTP_PORT: Invalid input: expected number, received NaN")
		case math.IsInf(n, 0):
			problems = append(problems, "KEPT_SMTP_PORT: Invalid input: expected number, received number")
		case n != math.Trunc(n):
			problems = append(problems, "KEPT_SMTP_PORT: Invalid input: expected int, received number")
		case n < 1:
			problems = append(problems, "KEPT_SMTP_PORT: Too small: expected number to be >=1")
		case n > 65535:
			problems = append(problems, "KEPT_SMTP_PORT: Too big: expected number to be <=65535")
		default:
			port = int(n)
		}
	}
	secure := env("KEPT_SMTP_SECURE")
	if !slices.Contains([]string{"", "true", "false"}, secure) {
		problems = append(problems, `KEPT_SMTP_SECURE: Invalid option: expected one of "true"|"false"`)
	}
	optional := func(name string) *string {
		if v := env(name); v != "" {
			return &v
		}
		return nil
	}
	user, password := optional("KEPT_SMTP_USER"), optional("KEPT_SMTP_PASSWORD")
	from := trimmed("KEPT_SMTP_FROM", 3)
	if len(problems) > 0 {
		return nil, errors.New("Invalid SMTP configuration (" + strings.Join(problems, "; ") + ")")
	}
	if host == "" || from == "" {
		return nil, nil
	}
	return &SMTPConfig{Host: host, Port: port, Secure: secure == "true" || secure == "" && port == 465,
		User: user, Password: password, From: from}, nil
}

// SMTPConfigFromEnv is ReadSMTPConfig of the process environment.
func SMTPConfigFromEnv() (*SMTPConfig, error) { return ReadSMTPConfig(os.Getenv) }

type smtpError struct{ code string }

// The server's words are left out: they may name the address.
func (e *smtpError) Error() string { return "mail delivery failed (" + e.code + ")" }

var smtpTimeout = 10 * time.Second

type smtpConn struct {
	conn net.Conn
	r    *bufio.Reader
}

func transportError(err error) error {
	var timeout net.Error
	if errors.As(err, &timeout) && timeout.Timeout() {
		return &smtpError{"ETIMEDOUT"}
	}
	return &smtpError{"ESOCKET"}
}

func (c *smtpConn) use(conn net.Conn) { c.conn, c.r = conn, bufio.NewReader(conn) }

// reply reads one, possibly multi-line, answer.
func (c *smtpConn) reply() (int, []string, error) {
	_ = c.conn.SetDeadline(time.Now().Add(smtpTimeout))
	var lines []string
	for {
		line, err := c.r.ReadSlice('\n')
		if errors.Is(err, io.EOF) {
			return 0, nil, &smtpError{"ECONNECTION"}
		}
		if errors.Is(err, bufio.ErrBufferFull) || len(lines) > 100 {
			return 0, nil, &smtpError{"EPROTOCOL"}
		}
		if err != nil {
			return 0, nil, transportError(err)
		}
		text := strings.TrimRight(string(line), "\r\n")
		if len(text) < 3 {
			return 0, nil, &smtpError{"EPROTOCOL"}
		}
		code, err := strconv.Atoi(text[:3])
		if err != nil {
			return 0, nil, &smtpError{"EPROTOCOL"}
		}
		lines = append(lines, strings.TrimPrefix(strings.TrimPrefix(text[3:], "-"), " "))
		if len(text) == 3 || text[3] != '-' {
			return code, lines, nil
		}
	}
}

func (c *smtpConn) write(data string) error {
	_ = c.conn.SetDeadline(time.Now().Add(smtpTimeout))
	if _, err := io.WriteString(c.conn, data); err != nil {
		return transportError(err)
	}
	return nil
}

// command sends a line and expects an answer of the given class, else failure.
func (c *smtpConn) command(line string, class int, failure string) ([]string, error) {
	if err := c.write(line + "\r\n"); err != nil {
		return nil, err
	}
	code, lines, err := c.reply()
	if err == nil && code/100 != class {
		err = &smtpError{failure}
	}
	return lines, err
}

func (s SMTPConfig) send(ctx context.Context, to string, m Message) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	dialer := net.Dialer{Timeout: smtpTimeout}
	raw, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(s.Host, strconv.Itoa(s.Port)))
	if err != nil {
		var resolve *net.DNSError
		if errors.As(err, &resolve) {
			return &smtpError{"EDNS"}
		}
		return transportError(err)
	}
	defer raw.Close()
	stop := context.AfterFunc(ctx, func() { _ = raw.Close() })
	defer stop()
	config := &tls.Config{ServerName: s.Host, RootCAs: s.roots, MinVersion: tls.VersionTLS12}
	c := &smtpConn{}
	upgrade := func(conn net.Conn) error {
		secured := tls.Client(conn, config)
		_ = secured.SetDeadline(time.Now().Add(smtpTimeout))
		if err := secured.HandshakeContext(ctx); err != nil {
			return &smtpError{"ETLS"}
		}
		c.use(secured)
		return nil
	}
	if s.Secure {
		if err := upgrade(raw); err != nil {
			return err
		}
	} else {
		c.use(raw)
	}
	if code, _, err := c.reply(); err != nil {
		return err
	} else if code != 220 {
		return &smtpError{"EPROTOCOL"}
	}
	name, err := os.Hostname()
	if err != nil || !strings.Contains(name, ".") {
		name = "[127.0.0.1]"
	}
	var extensions []string
	hello := func() error {
		lines, err := c.command("EHLO "+name, 2, "EPROTOCOL")
		var failed *smtpError
		if errors.As(err, &failed) && failed.code == "EPROTOCOL" {
			lines, err = c.command("HELO "+name, 2, "EPROTOCOL")
		}
		extensions = nil
		for _, l := range lines {
			extensions = append(extensions, strings.ToUpper(l))
		}
		return err
	}
	if err := hello(); err != nil {
		return err
	}
	if !s.Secure && slices.Contains(extensions, "STARTTLS") {
		if _, err := c.command("STARTTLS", 2, "ETLS"); err != nil {
			return err
		}
		// Anything sent along with the answer was not protected.
		if c.r.Buffered() > 0 {
			return &smtpError{"ETLS"}
		}
		if err := upgrade(c.conn); err != nil {
			return err
		}
		if err := hello(); err != nil {
			return err
		}
	}
	if err := s.login(c, extensions); err != nil {
		return err
	}
	from := parseMailbox(s.From).address
	recipient := parseMailbox(to).address
	if from == "" || recipient == "" || strings.ContainsAny(from+recipient, "<>\r\n") {
		return &smtpError{"EENVELOPE"}
	}
	options := ""
	if !isASCII(from+recipient) && slices.Contains(extensions, "SMTPUTF8") {
		options = " SMTPUTF8"
	}
	if _, err := c.command("MAIL FROM:<"+from+">"+options, 2, "EENVELOPE"); err != nil {
		return err
	}
	if _, err := c.command("RCPT TO:<"+recipient+">", 2, "EENVELOPE"); err != nil {
		return err
	}
	if _, err := c.command("DATA", 3, "EENVELOPE"); err != nil {
		return err
	}
	message := compose(s.From, to, m, time.Now(), messageToken())
	if err := c.write(dotStuff(message) + ".\r\n"); err != nil {
		return err
	}
	if code, _, err := c.reply(); err != nil {
		return err
	} else if code/100 != 2 {
		return &smtpError{"EMESSAGE"}
	}
	// The message is accepted; how the goodbye goes does not matter.
	_ = c.write("QUIT\r\n")
	return nil
}

// dotStuff makes every line end in CRLF and doubles a leading dot.
func dotStuff(message string) string {
	lines := strings.Split(strings.ReplaceAll(message, "\r\n", "\n"), "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	var b strings.Builder
	for _, l := range lines {
		if strings.HasPrefix(l, ".") {
			b.WriteByte('.')
		}
		b.WriteString(l + "\r\n")
	}
	return b.String()
}

func isASCII(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return r >= utf8.RuneSelf }) < 0
}

// login uses AUTH PLAIN, else LOGIN. A server that offers no authentication is
// used without.
func (s SMTPConfig) login(c *smtpConn, extensions []string) error {
	if s.User == nil {
		return nil
	}
	var methods []string
	offered := false
	for _, e := range extensions {
		if rest, ok := strings.CutPrefix(strings.Replace(e, "=", " ", 1), "AUTH "); ok {
			offered = true
			methods = append(methods, strings.Fields(rest)...)
		}
	}
	if !offered {
		return nil
	}
	password := ""
	if s.Password != nil {
		password = *s.Password
	}
	encode := base64.StdEncoding.EncodeToString
	steps := []string{"AUTH PLAIN " + encode([]byte("\x00"+*s.User+"\x00"+password))}
	if !slices.Contains(methods, "PLAIN") && slices.Contains(methods, "LOGIN") {
		steps = []string{"AUTH LOGIN", encode([]byte(*s.User)), encode([]byte(password))}
	}
	for i, step := range steps {
		class := 3
		if i == len(steps)-1 {
			class = 2
		}
		if _, err := c.command(step, class, "EAUTH"); err != nil {
			return err
		}
	}
	return nil
}
