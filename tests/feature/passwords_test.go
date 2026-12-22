package feature_test

import (
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.laravel.com/mail"
	"go.laravel.com/mailtest"

	"app/database/factories"
	"app/mails"
	"app/models"
	"app/tests"
)

const expiredReset = "El enlace venció o ya se usó. Pedí uno nuevo."

func TestUsersReplaceAForgottenPasswordAndAreSignedIn(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	user := client.Create(factories.User, func(user *models.User) { user.Email = "ana@example.com" })

	phone := client.NewBrowser()
	phone.PostJSON("/login", map[string]any{"email": "ana@example.com", "password": "password"}).AssertRedirect("/admin")

	client.Get("/forgot-password").AssertOK().AssertInertia("Auth/ForgotPassword")
	client.PostJSON("/forgot-password", map[string]any{"email": "Ana@example.com"}).
		AssertRedirect("/forgot-password").AssertProp("sent_to", "ana@example.com")

	link := resetLink(t, emails)
	emails.AssertQueued(func(m mails.ResetPassword, email mail.QueuedEmail) bool {
		return email.HasTo("ana@example.com") && email.Subject == "Cambiá tu contraseña de Bulto" &&
			strings.Contains(email.Text, m.URL) && !strings.Contains(email.HTML, "Laravel") && m.Name == user.Name
	})
	client.Get(link.RequestURI()).AssertOK().AssertInertia("Auth/ResetPassword").AssertProp("email", "ana@example.com")

	client.PostJSON(link.RequestURI(), map[string]any{"password": "corta"}).
		AssertUnprocessable().AssertInvalidMessage("password", "Usá 8 caracteres o más.")
	client.PostJSON(link.RequestURI(), map[string]any{"password": "nueva-clave"}).
		AssertRedirect("/admin").AssertAuthenticatedAs(&user)

	phone.Get("/admin").AssertRedirect("/login")

	other := client.NewBrowser()
	other.PostJSON("/login", map[string]any{"email": "ana@example.com", "password": "password"}).AssertUnprocessable()
	other.PostJSON("/login", map[string]any{"email": "ana@example.com", "password": "nueva-clave"}).AssertRedirect("/admin")

	third := client.NewBrowser()
	third.Get(link.RequestURI()).AssertRedirect("/forgot-password").AssertProp("error", expiredReset)
	third.PostJSON(link.RequestURI(), map[string]any{"password": "otra-clave"}).
		AssertRedirect("/forgot-password").AssertGuest()
}

func TestResetLinksExpire(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	client.Create(factories.User, func(user *models.User) { user.Email = "ana@example.com" })
	client.PostJSON("/forgot-password", map[string]any{"email": "ana@example.com"})
	link := resetLink(t, emails)

	client.Travel(2 * time.Hour)
	client.Get(link.RequestURI()).AssertRedirect("/forgot-password").AssertProp("error", expiredReset)
}

func TestResetLinksCannotBeAltered(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	client.Create(factories.User, func(user *models.User) { user.Email = "ana@example.com" })
	other := client.Create(factories.User)
	client.PostJSON("/forgot-password", map[string]any{"email": "ana@example.com"})
	link := resetLink(t, emails)

	path := strings.Split(link.Path, "/")
	path[2] = strconv.FormatInt(other.ID, 10)
	link.Path = strings.Join(path, "/")
	client.PostJSON(link.RequestURI(), map[string]any{"password": "nueva-clave"}).
		AssertRedirect("/forgot-password").AssertGuest()
}

func TestResetEmailsWaitAMinute(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	client.Create(factories.User, func(user *models.User) { user.Email = "ana@example.com" })

	for range 3 {
		client.PostJSON("/forgot-password", map[string]any{"email": "ana@example.com"}).AssertRedirect("/forgot-password")
	}
	emails.AssertQueuedTimes[mails.ResetPassword](1)
	client.Travel(61 * time.Second)
	client.PostJSON("/forgot-password", map[string]any{"email": "ana@example.com"})
	emails.AssertQueuedTimes[mails.ResetPassword](2)
}

func TestResettingConfirmsTheEmail(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	user := client.Create(factories.User.State(factories.Unverified))
	client.PostJSON("/forgot-password", map[string]any{"email": user.Email})

	client.PostJSON(resetLink(t, emails).RequestURI(), map[string]any{"password": "nueva-clave"}).AssertRedirect("/admin")
	client.Get("/email/verify").AssertRedirect("/admin")
}

func TestForgottenPasswordsDoNotRevealWhoHasAnAccount(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)

	client.PostJSON("/forgot-password", map[string]any{"email": "nadie@example.com"}).
		AssertRedirect("/forgot-password").AssertProp("sent_to", "nadie@example.com")
	emails.AssertQueuedTimes[mails.ResetPassword](0)
}

func resetLink(t *testing.T, emails *mailtest.Fake) *url.URL {
	t.Helper()
	sent := emails.Queued[mails.ResetPassword]()
	if len(sent) != 1 {
		t.Fatalf("queued %d reset emails, want 1", len(sent))
	}
	link, err := url.Parse(sent[0].Mailable.URL)
	if err != nil {
		t.Fatal(err)
	}
	return link
}
