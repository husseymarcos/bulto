package feature_test

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/mail"
	"go.laravel.com/mailtest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/mails"
	"app/models"
	"app/tests"
)

func TestNewAccountsVerifyTheirEmailBeforeUsingTheAdmin(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)

	client.PostJSON("/register", map[string]any{
		"name": "Ana", "company": "Distribuidora", "email": "ana@example.com",
		"password": "secret123",
	})
	user, err := model.Query[models.User]().WhereEq("email", "ana@example.com").First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	member, err := model.Query[models.WorkspaceMember]().WhereEq("user_id", user.ID).First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	dashboard := fmt.Sprintf("/admin/%d", member.WorkspaceID)

	client.Get(dashboard).AssertRedirect("/email/verify")
	// The registration redirect lands here, so this is the page verification returns to.
	client.Get("/bienvenida/empresa").AssertRedirect("/email/verify")
	client.Get("/email/verify").AssertOK().AssertInertia("Auth/VerifyEmail").AssertProp("email", "ana@example.com")

	emails.AssertQueued(func(m mails.VerifyEmail, email mail.QueuedEmail) bool {
		return email.HasTo("ana@example.com") && email.Subject == "Confirmá tu email en Bulto" &&
			strings.Contains(email.HTML, "Confirmar email") && strings.Contains(email.Text, m.URL) &&
			strings.Contains(email.HTML, "© Bulto.") && !strings.Contains(email.HTML, "All rights reserved") &&
			strings.Contains(email.HTML, "/icon-192.png") && !strings.Contains(email.HTML, "Laravel") && m.Name == "Ana"
	})

	client.Get(verificationPath(t, emails)).AssertRedirect("/bienvenida/empresa")
	client.Get("/bienvenida/empresa").AssertOK().AssertInertia("Onboarding/Company")
	client.Get(dashboard).AssertOK().AssertInertia("Admin/Dashboard")
	client.Get("/email/verify").AssertRedirect("/admin")
}

func TestUnverifiedUsersCanAskForANewLink(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	user := client.Create(factories.User.State(factories.Unverified))

	client.ActingAs(&user).Post("/email/verification-notification", nil).AssertRedirect("/")
	emails.AssertQueuedTimes[mails.VerifyEmail](1)

	verified := client.Create(factories.User)
	client.ActingAs(&verified).Post("/email/verification-notification", nil).AssertRedirect("/admin")
	emails.AssertQueuedTimes[mails.VerifyEmail](1)
}

func TestBrokenVerificationLinksSendUsersBackToTheNotice(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	user := client.Create(factories.User.State(factories.Unverified))
	other := client.Create(factories.User.State(factories.Unverified))

	client.ActingAs(&user).Post("/email/verification-notification", nil)
	link := verificationPath(t, emails)

	client.ActingAs(&user).Get(link+"x").AssertRedirect("/email/verify").
		AssertProp("error", "El enlace venció o no es válido. Pedí uno nuevo.")
	client.ActingAs(&other).Get(link).AssertRedirect("/email/verify")

	client.Travel(2 * time.Hour)
	client.ActingAs(&user).Get(link).AssertRedirect("/email/verify")

	client.AssertDatabaseHas("users", map[string]any{"id": user.ID, "email_verified_at": nil})
}

func verificationPath(t *testing.T, emails *mailtest.Fake) string {
	t.Helper()
	sent := emails.Queued[mails.VerifyEmail]()
	if len(sent) == 0 {
		t.Fatal("no verification email queued")
	}
	link, err := url.Parse(sent[len(sent)-1].Mailable.URL)
	if err != nil {
		t.Fatal(err)
	}
	return link.RequestURI()
}
