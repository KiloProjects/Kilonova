package email

import (
	"cmp"
	"context"
	"log/slog"
	"net"
	"net/smtp"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/KiloProjects/kilonova/domain/config"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"

	"github.com/KiloProjects/kilonova"
	"github.com/jordan-wright/email"
)

var (
	loggerOnce  sync.Once
	emailLogger *slog.Logger
)

var _ kilonova.Mailer = &emailer{}

type emailer struct {
	host string
	auth smtp.Auth
	from string
}

func (e *emailer) SendEmail(ctx context.Context, msg *kilonova.MailerMessage) error {
	loggerOnce.Do(func() {
		emailLogger = slog.New(slog.NewJSONHandler(config.LogWriter("email.log", 200), &slog.HandlerOptions{
			Level: slog.LevelInfo,
		}))
	})

	ctx, span := otel.Tracer("email").Start(ctx, "SendEmail")
	defer span.End()
	span.SetAttributes(attribute.String("email", msg.To), attribute.String("subject", msg.Subject))

	err := build(e.from, msg).Send(e.host, e.auth)
	if err != nil {
		emailLogger.ErrorContext(ctx, "Error sending email", slog.Any("err", err))
	} else {
		emailLogger.InfoContext(ctx, "Sent email", slog.Any("email", msg.To), slog.String("subject", msg.Subject))
	}
	return err
}

func build(from string, msg *kilonova.MailerMessage) *email.Email {
	em := email.NewEmail()

	em.From = from
	em.To = []string{msg.To}
	if msg.ReplyTo != "" {
		em.ReplyTo = []string{msg.ReplyTo}
	}

	em.Subject = msg.Subject
	em.Text = []byte(msg.PlainContent)
	em.HTML = []byte(msg.HTMLContent)
	return em
}

// fileMailer writes each message to its own .eml file instead of sending it.
type fileMailer struct{ dir, from string }

func (f fileMailer) SendEmail(ctx context.Context, msg *kilonova.MailerMessage) error {
	raw, err := build(f.from, msg).Bytes()
	if err != nil {
		return err
	}
	// The address comes from users: keep it from naming anything outside dir.
	to := strings.Map(func(r rune) rune {
		if r == '@' || r == '.' || r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return '_'
	}, msg.To)
	// Time first, so the directory lists in send order.
	name := filepath.Join(f.dir, time.Now().UTC().Format("20060102T150405.000000")+"-"+to+".eml")
	slog.InfoContext(ctx, "Wrote email to a file instead of sending it", slog.String("file", name), slog.String("subject", msg.Subject))
	return os.WriteFile(name, raw, 0o600)
}

// NewFileMailer builds a mailer that sends nothing: every message becomes an
// .eml file in dir. from defaults to a placeholder address.
func NewFileMailer(dir, from string) (kilonova.Mailer, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return fileMailer{dir, cmp.Or(from, "kilonova@localhost")}, nil
}

// NewMailer builds an SMTP mailer. hostPort is "host:port"; sendAs defaults to username.
func NewMailer(hostPort, username, password, sendAs string) (kilonova.Mailer, error) {
	host, _, err := net.SplitHostPort(hostPort)
	if err != nil {
		return nil, err
	}
	return &emailer{hostPort, smtp.PlainAuth("", username, password, host), cmp.Or(sendAs, username)}, nil
}
