package mail

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/smtp"
	"net/textproto"
	"strconv"
	"time"
)

// Server is a mail server that takes emails for others
type Server struct {
	Host     string
	Port     int
	User     string
	Password string
	// Timeout bounds the connection and each message, so that a stuck server
	// can't hold up everything; 30 seconds when it isn't set
	Timeout time.Duration
}

// Account is a mail server with the address that emails come from
type Account struct {
	Server Server
	From   string // an address, or Name <address>
}

// Validate finds mistakes that would only show when the first email is sent
func (a Account) Validate() error {
	if _, err := sender(a.From); err != nil {
		return err
	}
	if a.Server.Port < 1 || a.Server.Port > 65535 {
		return fmt.Errorf("%d is not a port, such as 587", a.Server.Port)
	}
	if (a.Server.User == "") != (a.Server.Password == "") {
		return errors.New("the user name and the password go together")
	}
	return nil
}

// implicitTLS is the port where the connection is encrypted from the start
const implicitTLS = 465

func (s Server) timeout() time.Duration {
	if s.Timeout > 0 {
		return s.Timeout
	}
	return 30 * time.Second
}

// Send sends one message
func (s Server) Send(m Message) error {
	conn, err := s.Dial()
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := conn.Send(m); err != nil {
		return err
	}
	return conn.Quit()
}

// Conn is an open connection, for several messages
type Conn struct {
	raw     net.Conn
	client  *smtp.Client
	timeout time.Duration
	used    bool
}

// Dial connects and signs in. The connection is encrypted when the server
// offers it. A password is never sent over one that isn't, except on this
// machine.
func (s Server) Dial() (*Conn, error) {
	ctx, cancel := context.WithTimeout(context.Background(), s.timeout())
	defer cancel()
	raw, err := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(s.Host, strconv.Itoa(s.Port)))
	if err != nil {
		return nil, fmt.Errorf("connect to SMTP server: %w", err)
	}
	if err := raw.SetDeadline(time.Now().Add(s.timeout())); err != nil {
		raw.Close()
		return nil, err
	}
	encryption := &tls.Config{ServerName: s.Host, MinVersion: tls.VersionTLS12}
	if s.Port == implicitTLS {
		raw = tls.Client(raw, encryption)
	}
	client, err := smtp.NewClient(raw, s.Host)
	if err != nil {
		raw.Close()
		return nil, fmt.Errorf("start SMTP session: %w", err)
	}
	conn := &Conn{raw: raw, client: client, timeout: s.timeout()}
	if err := s.signIn(client, encryption); err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}

func (s Server) signIn(client *smtp.Client, encryption *tls.Config) error {
	if ok, _ := client.Extension("STARTTLS"); ok && s.Port != implicitTLS {
		if err := client.StartTLS(encryption); err != nil {
			return fmt.Errorf("STARTTLS: %w", err)
		}
	}
	if s.User == "" || s.Password == "" {
		return nil
	}
	if ok, _ := client.Extension("AUTH"); !ok {
		return errors.New("SMTP server does not support AUTH")
	}
	if err := client.Auth(smtp.PlainAuth("", s.User, s.Password, s.Host)); err != nil {
		return fmt.Errorf("SMTP auth: %w", err)
	}
	return nil
}

// Send sends a message over the connection. After an error for which Refused
// is true, the connection can still be used for others.
func (c *Conn) Send(m Message) error {
	from, err := sender(m.From)
	if err != nil {
		return err
	}
	text, err := m.bytes(time.Now())
	if err != nil {
		return err
	}
	if err := c.raw.SetDeadline(time.Now().Add(c.timeout)); err != nil {
		return err
	}
	if c.used {
		if err := c.client.Reset(); err != nil {
			return err
		}
	}
	c.used = true
	if err := c.client.Mail(from); err != nil {
		return err
	}
	for _, to := range m.To {
		if err := c.client.Rcpt(to); err != nil {
			return &recipientError{err}
		}
	}
	w, err := c.client.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(text); err != nil {
		return err
	}
	return w.Close()
}

// Quit ends the session properly
func (c *Conn) Quit() error { return c.client.Quit() }

// Close drops the connection
func (c *Conn) Close() { c.client.Close() }

// recipientError is the server's answer to the address of a recipient
type recipientError struct{ err error }

func (e *recipientError) Error() string { return e.err.Error() }
func (e *recipientError) Unwrap() error { return e.err }

// Refused reports whether the server answered that it doesn't take mail for
// this recipient, now or ever. Other errors are about the server itself.
func Refused(err error) bool {
	var recipient *recipientError
	var answer *textproto.Error
	return errors.As(err, &recipient) && errors.As(err, &answer)
}

// RefusedForGood reports whether trying again later is of no use
func RefusedForGood(err error) bool {
	var answer *textproto.Error
	return Refused(err) && errors.As(err, &answer) && answer.Code >= 500
}
