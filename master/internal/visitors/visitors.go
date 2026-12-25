// Package visitors sends incident news by email to people who asked for it on
// the status page. They hear about public services only, and nothing that the
// status page doesn't say too.
//
//	Subscribe → a link by email → Confirm → news → Unsubscribe deletes them
//
// What is to be told is read from the database, and so is who had it already.
// A restart loses nothing and sends nothing twice.
package visitors

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	netmail "net/mail"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/stealthy-developer/UptimeHub/master/internal/languages"
	"github.com/stealthy-developer/UptimeHub/master/internal/mail"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

const (
	poll = 30 * time.Second

	// settle is how old news is before it is sent. A service that is back by
	// then sends nothing.
	settle = 2 * time.Minute
	// gap is the least time between two emails. What happens meanwhile is in
	// the next one.
	gap = 5 * time.Minute
	// After busyMails emails in a day, automatic news waits for busyGap, so
	// that a service that goes up and down all day doesn't fill inboxes
	busyMails = 10
	busyGap   = time.Hour
	// stale is when news is too old to send, as after the mail server was set
	// up for the first time
	stale = 3 * time.Hour

	// keepTrying is how long an email that can't be sent is tried again
	keepTrying = 24 * time.Hour
	retryPause = 2 * time.Minute
	// maxFailures refused emails in a row end a subscription
	maxFailures = 5
	// perConnection is after how many emails to connect again, because
	// servers put a limit on that
	perConnection = 50

	// confirmWithin is how long the link in the first email works
	confirmWithin = 48 * time.Hour
	// askAgain is how soon an address can be sent that link again
	askAgain = time.Hour

	keepMails = 30 * 24 * time.Hour
)

// State tells how sending goes
type State struct {
	Confirmed int64 `json:"confirmed"`
	Waiting   int64 `json:"waiting"` // haven't opened the link yet
	// Problem is why the last email could not be sent, empty when it was
	Problem      string     `json:"problem"`
	ProblemSince *time.Time `json:"problem_since"`
	LastMailAt   *time.Time `json:"last_mail_at"` // the last one with news
}

// Service keeps the subscriptions and sends the emails
type Service struct {
	db      *gorm.DB
	account mail.Account
	// publicURL is where people open the status page. The links in emails
	// lead there.
	publicURL string

	letters chan letter // to one person, on its way

	mu           sync.Mutex
	problem      string
	problemSince time.Time

	retryAt time.Time // when sending is tried again after a problem
	cleaned time.Time
}

// letter is an email to one person that is not about an incident
type letter struct{ to, subject, text, token, language string }

// New creates the service; Start sends the emails
func New(db *gorm.DB, account mail.Account, publicURL string) *Service {
	return &Service{db: db, account: account, publicURL: strings.TrimRight(publicURL, "/"), letters: make(chan letter, 100)}
}

// Start sends emails until ctx is cancelled
func (s *Service) Start(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(poll)
		defer ticker.Stop()
		for {
			if err := s.process(ctx, time.Now()); err != nil && ctx.Err() == nil {
				log.Printf("⚠️  Sending news to the status page's visitors failed, trying again: %v", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	// On its own, so that nobody waits for a link while news goes out
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case l := <-s.letters:
				if err := s.send(l); err != nil {
					log.Printf("⚠️  An email to a visitor of the status page could not be sent: %v", err)
				}
			}
		}
	}()
	log.Printf("✉️  Visitors of the status page can get news by email, sent through %s", s.account.Server.Host)
}

// ─── Subscriptions ──────────────────────────────────────────────────

// ErrBusy means that too many emails are waiting to be sent
var ErrBusy = errors.New("too many people are signing up right now")

// Subscribe sends a link to an address, with which its owner can confirm that
// they want news. Whoever asks gets the same answer whether the address is
// known or not, so nobody can find out who has signed up.
// language is the one of the page where they ask, such as de.
func (s *Service) Subscribe(email, language string, now time.Time) error {
	if !languages.Known(language) {
		language = ""
	}
	random := make([]byte, 32)
	if _, err := rand.Read(random); err != nil {
		return err
	}
	fresh := models.Subscriber{Email: email, Token: hex.EncodeToString(random), AskedAt: now, Language: language}
	created := s.db.Clauses(clause.OnConflict{DoNothing: true}).Create(&fresh)
	if created.Error != nil {
		return created.Error
	}
	var person models.Subscriber
	if err := s.db.First(&person, "email = ?", email).Error; err != nil {
		return err
	}
	if person.Token != fresh.Token {
		if now.Sub(person.AskedAt) < askAgain {
			return nil // that email is on its way, or in their inbox
		}
		changes := map[string]interface{}{"asked_at": now}
		if person.ConfirmedAt == nil {
			// Not for somebody who gets emails: anybody can type an address
			changes["language"], person.Language = language, language
		}
		if err := s.db.Model(&models.Subscriber{}).Where("id = ?", person.ID).Updates(changes).Error; err != nil {
			return err
		}
	}

	site := s.site()
	name, in := title(site), speak(languageFor(site, person))
	l := letter{to: email, token: person.Token, language: in.code}
	if person.ConfirmedAt == nil {
		l.subject = in.Fill("mailConfirm", "name", name)
		l.text = in.say("mailAsked", "name", name) + "\n\n" + in.Texts["mailConfirmLink"] + "\n" + s.link("confirm", person.Token) + "\n\n" + in.Texts["mailConfirmEnd"] + "\n"
	} else {
		l.subject = in.Fill("mailKnown", "name", name)
		l.text = in.say("mailAsked", "name", name) + " " + in.Texts["mailKnownText"] + "\n\n" + in.Texts["mailLeave"] + "\n" + s.link("leave", person.Token) + "\n"
	}
	select {
	case s.letters <- l:
		return nil
	default:
		return ErrBusy
	}
}

// Confirm starts a subscription and reports whether there was one to start
func (s *Service) Confirm(token string, now time.Time) (bool, error) {
	person, err := s.byToken(token)
	if err != nil || person == nil {
		return false, err
	}
	if person.ConfirmedAt != nil {
		return true, nil // pressed twice
	}
	if now.Sub(person.AskedAt) > confirmWithin {
		return false, nil
	}
	return true, s.db.Model(person).Updates(map[string]interface{}{"confirmed_at": now, "failures": 0}).Error
}

// Unsubscribe deletes a subscription. One that is gone already is fine too.
func (s *Service) Unsubscribe(token string) error {
	person, err := s.byToken(token)
	if err != nil || person == nil {
		return err
	}
	return s.db.Delete(&models.Subscriber{}, "id = ?", person.ID).Error
}

func (s *Service) byToken(token string) (*models.Subscriber, error) {
	if len(token) != 64 {
		return nil, nil
	}
	var person models.Subscriber
	if err := s.db.Limit(1).Find(&person, "token = ?", token).Error; err != nil || person.ID == uuid.Nil {
		return nil, err
	}
	return &person, nil
}

// SendTest sends an email to somebody of the team and returns what happened
func (s *Service) SendTest(to string) error {
	name := s.siteName()
	return s.send(letter{to: to, subject: "Test: news about " + name,
		text: "This is a test. Emails to the visitors of your status page arrive.\n\n" + s.publicURL + "\n"})
}

// State tells how many subscriptions there are and how sending goes
func (s *Service) State() (State, error) {
	var state State
	people := func() *gorm.DB { return s.db.Model(&models.Subscriber{}) }
	if err := people().Where("confirmed_at IS NOT NULL").Count(&state.Confirmed).Error; err != nil {
		return state, err
	}
	if err := people().Where("confirmed_at IS NULL").Count(&state.Waiting).Error; err != nil {
		return state, err
	}
	var last models.VisitorMail
	if err := s.db.Order("created_at DESC").Limit(1).Find(&last).Error; err != nil {
		return state, err
	}
	if last.ID != uuid.Nil {
		state.LastMailAt = &last.CreatedAt
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if state.Problem = s.problem; state.Problem != "" {
		since := s.problemSince
		state.ProblemSince = &since
	}
	return state, nil
}

// remember keeps what went wrong for State. An address that is refused says
// nothing about the mail server.
func (s *Service) remember(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case err == nil || mail.Refused(err):
		s.problem = ""
	default:
		if s.problem == "" {
			s.problemSince = time.Now()
		}
		s.problem = err.Error()
	}
}

// ─── Emails ─────────────────────────────────────────────────────────

func (s *Service) site() models.Site {
	var site models.Site
	if err := s.db.Select("id", "title", "language").Limit(1).Find(&site, "id = ?", models.SiteID).Error; err != nil {
		return models.Site{}
	}
	return site
}

func title(site models.Site) string {
	if site.Title == "" {
		return "UptimeHub"
	}
	return site.Title
}

func (s *Service) siteName() string { return title(s.site()) }

// languageFor returns the language that a visitor gets emails in: the one for
// everybody, else the one of the page where they signed up
func languageFor(site models.Site, person models.Subscriber) string {
	for _, code := range []string{site.Language, person.Language} {
		if languages.Known(code) {
			return code
		}
	}
	return languages.English
}

// link leads to the page where people confirm or leave. It only shows a
// button: some mail programs open every link to look for viruses.
func (s *Service) link(what, token string) string {
	return s.publicURL + "/subscribe?" + what + "=" + token
}

// from adds the status page's name to the sender, unless it has one
func (s *Service) from(name string) string {
	address, err := netmail.ParseAddress(s.account.From)
	if err != nil || address.Name != "" {
		return s.account.From
	}
	address.Name = name
	return address.String()
}

func (s *Service) send(l letter) error {
	err := s.account.Server.Send(mail.Message{From: s.from(s.siteName()), To: []string{l.to}, Subject: l.subject, Text: l.text, Headers: s.headers(l.token, l.language)})
	s.remember(err)
	return err
}

// headers say which language it is, and give mail programs an unsubscribe
// button of their own
func (s *Service) headers(token, language string) map[string]string {
	if token == "" {
		return nil
	}
	return map[string]string{
		"Content-Language":      languages.Tag(language),
		"List-Unsubscribe":      "<" + s.publicURL + "/api/subscribers/unsubscribe?token=" + token + ">",
		"List-Unsubscribe-Post": "List-Unsubscribe=One-Click",
	}
}

func (s *Service) newsMessage(m models.VisitorMail, person models.Subscriber, site models.Site) mail.Message {
	in, subject, body := speak(languageFor(site, person)), m.Subject, m.Body
	if in.code != languages.English {
		if m.Bodies[in.code] == "" {
			// Written when nobody needed that language
			in = speak(languages.English)
		} else {
			subject, body = m.Subjects[in.code], m.Bodies[in.code]
		}
	}
	return mail.Message{
		From: s.from(title(site)), To: []string{person.Email}, Subject: subject, Headers: s.headers(person.Token, in.code),
		Text: body + "\n\n" + in.Fill("mailPage", "link", s.publicURL) + "\n\n--\n" + in.Texts["mailWhy"] + "\n" + s.link("leave", person.Token) + "\n",
	}
}

// process writes the email that is due, if any, and sends what is waiting
func (s *Service) process(ctx context.Context, now time.Time) error {
	if now.Sub(s.cleaned) >= time.Hour {
		if err := s.clean(now); err != nil {
			return err
		}
		s.cleaned = now
	}
	if err := s.collect(now); err != nil {
		return err
	}
	if now.Before(s.retryAt) {
		return nil
	}
	wait, err := s.deliver(ctx, now)
	if wait || err != nil {
		s.retryAt = now.Add(retryPause)
	}
	return err
}

// clean forgets people who never confirmed, and old emails
func (s *Service) clean(now time.Time) error {
	if err := s.db.Delete(&models.Subscriber{}, "confirmed_at IS NULL AND asked_at < ?", now.Add(-confirmWithin)).Error; err != nil {
		return err
	}
	return s.db.Delete(&models.VisitorMail{}, "created_at < ?", now.Add(-keepMails)).Error
}

// deliver sends the emails that not everybody has yet. wait is true when some
// are left for later.
func (s *Service) deliver(ctx context.Context, now time.Time) (wait bool, err error) {
	var mails []models.VisitorMail
	if err := s.db.Where("done_at IS NULL").Order("created_at").Find(&mails).Error; err != nil {
		return false, err
	}
	var conn *mail.Conn
	sent := 0
	defer func() {
		if conn != nil {
			_ = conn.Quit()
			conn.Close()
		}
	}()
	if len(mails) == 0 {
		return false, nil
	}
	site := s.site()
	for _, m := range mails {
		var people []models.Subscriber
		if err := s.db.Where("confirmed_at <= ? AND (mailed_at IS NULL OR mailed_at < ?)", m.CreatedAt, m.CreatedAt).
			Order("id").Find(&people).Error; err != nil {
			return false, err
		}
		left := false
		for _, person := range people {
			if ctx.Err() != nil {
				return true, nil
			}
			if conn != nil && sent%perConnection == 0 {
				_ = conn.Quit()
				conn.Close()
				conn = nil
			}
			if conn == nil {
				if conn, err = s.account.Server.Dial(); err != nil {
					s.remember(err)
					return true, s.giveUp(m, now, err)
				}
			}
			err := conn.Send(s.newsMessage(m, person, site))
			sent++
			s.remember(err)
			switch {
			case err != nil && !mail.Refused(err):
				return true, s.giveUp(m, now, err)
			case err != nil && !mail.RefusedForGood(err):
				left = true
				continue
			case err != nil && person.Failures+1 >= maxFailures:
				log.Println("✉️  The mail server has refused a visitor's address again and again, so it is removed")
				err = s.db.Delete(&models.Subscriber{}, "id = ?", person.ID).Error
			case err != nil:
				err = s.had(person, m, person.Failures+1)
			default:
				err = s.had(person, m, 0)
			}
			if err != nil {
				return true, err
			}
		}
		if left && now.Sub(m.CreatedAt) < keepTrying {
			wait = true
			continue
		}
		if err := s.db.Model(&m).Update("done_at", now).Error; err != nil {
			return true, err
		}
		if len(people) > 0 {
			log.Printf("✉️  Visitors of the status page were told: %q", m.Subject)
		}
	}
	return wait, nil
}

// giveUp ends an email that couldn't be sent for a day, because old news helps
// nobody
func (s *Service) giveUp(m models.VisitorMail, now time.Time, why error) error {
	if now.Sub(m.CreatedAt) < keepTrying {
		return fmt.Errorf("%q: %w", m.Subject, why)
	}
	log.Printf("❌ %q was never sent to the visitors of the status page: %v", m.Subject, why)
	return s.db.Model(&m).Update("done_at", now).Error
}

func (s *Service) had(person models.Subscriber, m models.VisitorMail, failures int) error {
	return s.db.Model(&models.Subscriber{}).Where("id = ?", person.ID).
		Updates(map[string]interface{}{"mailed_at": m.CreatedAt, "failures": failures}).Error
}
