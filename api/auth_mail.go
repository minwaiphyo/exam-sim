package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/mail"
	"net/smtp"
	"os"
	"strings"
	"time"
)

func configureVerification(secureCookies bool) (verificationEmail, error) {
	secret := os.Getenv("EXAMSIM_VERIFICATION_SECRET")
	const developmentSecret = "examsim-local-mailpit-verification-key"
	if len(secret) < 32 || (secureCookies && secret == developmentSecret) {
		return verificationEmail{}, errors.New("set EXAMSIM_VERIFICATION_SECRET to a private random value of at least 32 characters")
	}
	addr := os.Getenv("EXAMSIM_SMTP_ADDR")
	host, _, err := net.SplitHostPort(addr)
	if err != nil || host == "" {
		return verificationEmail{}, errors.New("set EXAMSIM_SMTP_ADDR to the SMTP host and port")
	}
	from := os.Getenv("EXAMSIM_SMTP_FROM")
	parsed, err := mail.ParseAddress(from)
	if err != nil || parsed.Address != from || strings.ContainsAny(from, "\r\n") {
		return verificationEmail{}, errors.New("set EXAMSIM_SMTP_FROM to a sender email address")
	}
	username, password := os.Getenv("EXAMSIM_SMTP_USERNAME"), os.Getenv("EXAMSIM_SMTP_PASSWORD")
	if (username == "") != (password == "") {
		return verificationEmail{}, errors.New("configure both SMTP username and password")
	}
	sender := smtpAuthSender{
		addr: addr, host: host, from: from, username: username, password: password,
		allowPlain: !secureCookies && addr == "mailpit:1025" && username == "",
	}
	return verificationEmail{key: []byte(secret), send: sender.send}, nil
}

type smtpAuthSender struct {
	addr, host, from, username, password string
	allowPlain                           bool
}

func (s smtpAuthSender) send(ctx context.Context, recipient, subject, body string) error {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", s.addr)
	if err != nil {
		return err
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return err
	}
	client, err := smtp.NewClient(conn, s.host)
	if err != nil {
		return err
	}
	defer client.Close()

	if !s.allowPlain {
		if err := client.StartTLS(&tls.Config{ServerName: s.host, MinVersion: tls.VersionTLS12}); err != nil {
			return err
		}
	}
	if s.username != "" {
		if err := client.Auth(smtp.PlainAuth("", s.username, s.password, s.host)); err != nil {
			return err
		}
	}
	if err := client.Mail(s.from); err != nil {
		return err
	}
	if err := client.Rcpt(recipient); err != nil {
		return err
	}
	writer, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(writer, "From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s", s.from, recipient, subject, body); err != nil {
		return err
	}
	return writer.Close()
}
