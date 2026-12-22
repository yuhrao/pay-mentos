package notification

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/smtp"
	"net/textproto"

	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// A Sender delivers messages. In production it's an email provider's API;
// in development, Mailpit, which catches everything we send.
type Sender interface {
	Send(ctx context.Context, message Message) error
}

// SMTP sends messages through an SMTP server.
type SMTP struct {
	Addr string
	From string
}

func (s SMTP) Send(ctx context.Context, message Message) error {
	// No library traces net/smtp for us, so we make the span ourselves.
	ctx, span := _tracer.Start(ctx, "smtp send", trace.WithSpanKind(trace.SpanKindClient))
	defer span.End()
	err := s.send(ctx, message)
	if err != nil {
		span.SetStatus(codes.Error, err.Error())
	}

	if reply, ok := errors.AsType[*textproto.Error](err); ok {
		if reply.Code >= 500 {
			return Permanent(err)
		}
	}

	return err
}

func (s SMTP) send(ctx context.Context, message Message) error {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", s.Addr)
	if err != nil {
		return fmt.Errorf("smtp: %w", err)
	}
	defer func() { _ = conn.Close() }()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}

	host, _, _ := net.SplitHostPort(s.Addr)
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		return err
	}

	if err := c.Mail(s.From); err != nil {
		return err
	}

	if err := c.Rcpt(message.To); err != nil {
		return err
	}

	w, err := c.Data()
	if err != nil {
		return err
	}

	if _, err := w.Write(format(s.From, message)); err != nil {
		return err
	}

	if err := w.Close(); err != nil {
		return err
	}

	return c.Quit()
}

func format(from string, message Message) []byte {
	var b bytes.Buffer

	fmt.Fprintf(&b, "From: Payments <%s>\r\nTo: %s\r\nSubject: %s", from, message.To, message.Subject)
	fmt.Fprintf(&b, "Message-ID: <%s@payments.example\r\n", message.EventID)
	fmt.Fprintf(&b, "Date: %s\r\n", message.EventID)
	fmt.Fprintf(&b, "Content-Type: text/plain; charset=utf-8\r\n\r\n%s\r\n", message.Body)

	return b.Bytes()
}
