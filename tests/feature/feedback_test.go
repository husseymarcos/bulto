package feature_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"go.laravel.com/mail"
	"go.laravel.com/mailtest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/mails"
	"app/models"
	"app/tests"
)

func TestAdminAndRepCanSubmitFeedbackWithContextAndNotificationEmail(t *testing.T) {
	t.Setenv("FEEDBACK_TO_EMAIL", "hola@bulto.click")

	s := newLinksSetup(t)
	emails := mailtest.New(s.client)

	// Admin submits an improvement from products page.
	s.client.ActingAs(s.admin.User).
		WithHeader("Referer", s.base+"/products").
		PostJSON("/admin/feedback", map[string]any{
			"category":     "improvement",
			"message":      "  Estaría bueno poder duplicar una lista de precios.  ",
			"workspace_id": s.workspace.ID,
			"page_path":    fmt.Sprintf("/admin/%d/products", s.workspace.ID),
		}).
		AssertRedirect(s.base + "/products")

	saved, err := model.Query[models.FeedbackMessage]().WhereEq("user_id", s.admin.User.ID).First(s.client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if saved.Category != models.FeedbackImprovement {
		t.Fatalf("expected improvement, got %q", saved.Category)
	}
	if saved.Message != "Estaría bueno poder duplicar una lista de precios." {
		t.Fatalf("expected trimmed message, got %q", saved.Message)
	}
	if saved.WorkspaceID == nil || *saved.WorkspaceID != s.workspace.ID {
		t.Fatalf("expected workspace_id %d, got %v", s.workspace.ID, saved.WorkspaceID)
	}
	if saved.MemberRole != string(models.RoleAdmin) {
		t.Fatalf("expected admin role, got %q", saved.MemberRole)
	}
	if saved.PagePath != fmt.Sprintf("/admin/%d/products", s.workspace.ID) {
		t.Fatalf("unexpected page_path: %q", saved.PagePath)
	}

	emails.AssertQueued(func(m mails.FeedbackReceived, email mail.QueuedEmail) bool {
		return email.HasTo("hola@bulto.click") &&
			len(email.ReplyTo) == 1 && email.ReplyTo[0].Email == s.admin.User.Email &&
			email.Subject == fmt.Sprintf("[Bulto · Mejora] %s", s.admin.User.Name) &&
			strings.Contains(email.HTML, saved.Message) &&
			strings.Contains(email.HTML, s.workspace.Name) &&
			strings.Contains(email.HTML, saved.PagePath) &&
			m.MemberRole == "admin"
	})

	// Rep can also submit feedback with their role recorded.
	s.repClient().
		WithHeader("Referer", s.base+"/quotes").
		PostJSON("/admin/feedback", map[string]any{
			"category":     "question",
			"message":      "¿Cómo filtro pedidos por fecha?",
			"workspace_id": s.workspace.ID,
			"page_path":    fmt.Sprintf("/admin/%d/quotes", s.workspace.ID),
		}).
		AssertRedirect(s.base + "/quotes")

	repSaved, err := model.Query[models.FeedbackMessage]().WhereEq("user_id", s.rep.User.ID).First(s.client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if repSaved.MemberRole != string(models.RoleRep) || repSaved.Category != models.FeedbackQuestion {
		t.Fatalf("unexpected rep feedback: role=%q category=%q", repSaved.MemberRole, repSaved.Category)
	}
	emails.AssertQueuedTimes[mails.FeedbackReceived](2)
}

func TestFeedbackPersistsWithoutEmailWhenRecipientIsUnset(t *testing.T) {
	t.Setenv("FEEDBACK_TO_EMAIL", "")

	client := tests.New(t)
	emails := mailtest.New(client)
	user := client.Create(factories.User)

	client.ActingAs(&user).
		WithHeader("Referer", "/admin").
		PostJSON("/admin/feedback", map[string]any{
			"category":  "bug",
			"message":   "No pude guardar el cambio de moneda.",
			"page_path": "/admin",
		}).
		AssertRedirect("/admin")

	client.AssertDatabaseHas("feedback_messages", map[string]any{
		"user_id":   user.ID,
		"category":  "bug",
		"page_path": "/admin",
	})
	emails.AssertQueuedTimes[mails.FeedbackReceived](0)
}

func TestFeedbackEnforcesAuthMembershipAndValidation(t *testing.T) {
	s := newLinksSetup(t)
	outsider := s.client.Create(factories.User)
	unverified := s.client.Create(factories.User.State(factories.Unverified))

	// Guest is rejected.
	s.client.PostJSON("/admin/feedback", map[string]any{
		"category": "question",
		"message":  "Hola desde afuera",
	}).AssertStatus(http.StatusUnauthorized)

	// Unverified user is rejected.
	s.client.ActingAs(&unverified).PostJSON("/admin/feedback", map[string]any{
		"category": "question",
		"message":  "Hola sin verificar",
	}).AssertStatus(http.StatusForbidden)

	// Non-member cannot attach another workspace's ID.
	s.client.ActingAs(&outsider).PostJSON("/admin/feedback", map[string]any{
		"category":     "bug",
		"message":      "Intento adjuntar otro workspace",
		"workspace_id": s.workspace.ID,
	}).AssertStatus(http.StatusForbidden)

	// Inactive member cannot attach the workspace either.
	inactiveUser := s.client.Create(factories.User)
	s.client.Create(factories.WorkspaceMember.Recycle(s.workspace).Recycle(inactiveUser).State(factories.Inactive))
	s.client.ActingAs(&inactiveUser).PostJSON("/admin/feedback", map[string]any{
		"category":     "bug",
		"message":      "Miembro inactivo adjuntando workspace",
		"workspace_id": s.workspace.ID,
	}).AssertStatus(http.StatusForbidden)

	// Member of another workspace cannot attach this workspace's ID.
	otherWorkspace := s.client.Create(factories.Workspace)
	otherMemberUser := s.client.Create(factories.User)
	s.client.Create(factories.WorkspaceMember.Recycle(otherWorkspace).Recycle(otherMemberUser))
	s.client.ActingAs(&otherMemberUser).PostJSON("/admin/feedback", map[string]any{
		"category":     "bug",
		"message":      "Miembro de otro workspace adjuntando este",
		"workspace_id": s.workspace.ID,
	}).AssertStatus(http.StatusForbidden)

	// Invalid category, too-short message, and whitespace-padded short message fail validation.
	s.client.ActingAs(s.admin.User).PostJSON("/admin/feedback", map[string]any{
		"category": "invalid",
		"message":  "ok",
	}).AssertUnprocessable()
	s.client.ActingAs(s.admin.User).PostJSON("/admin/feedback", map[string]any{
		"category": "bug",
		"message":  " a ",
	}).AssertUnprocessable()

	count, err := model.Query[models.FeedbackMessage]().Count(s.client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("expected 0 persisted feedback messages, got %d", count)
	}
}

func TestFeedbackSubmitReadsMemberAndWorkspaceOnce(t *testing.T) {
	t.Setenv("FEEDBACK_TO_EMAIL", "")

	client, stop, start := newClientWithQueryLog(t)
	workspace := client.Create(factories.Workspace)
	admin := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	client = client.ActingAs(admin.User).WithoutRedirects()

	start()
	client.WithHeader("Referer", "/admin").PostJSON("/admin/feedback", map[string]any{
		"category":     "bug",
		"message":      "No pude guardar el cambio de moneda.",
		"workspace_id": workspace.ID,
		"page_path":    "/admin",
	}).AssertRedirect("/admin")
	queries := stop()

	// Count each statement once, even when it joins both tables: the
	// membership check and the workspace fetch are a single JOIN.
	var reads []string
	for _, q := range queries {
		if countTableSelects([]string{q}, "workspace_members") > 0 || countTableSelects([]string{q}, "workspaces") > 0 {
			reads = append(reads, q)
		}
	}
	t.Logf("member/workspace reads = %d, total queries = %d\n%s", len(reads), len(queries), strings.Join(reads, "\n"))
	if len(reads) != 1 {
		t.Fatalf("member/workspace reads = %d, want 1\nqueries:\n%s", len(reads), strings.Join(reads, "\n"))
	}
	if !strings.Contains(strings.ToLower(reads[0]), "join") {
		t.Fatalf("the single read is not a JOIN:\n%s", reads[0])
	}
}
