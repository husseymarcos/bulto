package feedback

import (
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/httperr"
	"app/mails"
	"app/models"
)

type feedbackForm struct {
	Category    models.FeedbackCategory `json:"category"`
	Message     string                  `json:"message"`
	WorkspaceID *int64                  `json:"workspace_id"`
	PagePath    string                  `json:"page_path"`
}

func (f *feedbackForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Category, rule.Required, rule.In(
			models.FeedbackImprovement,
			models.FeedbackQuestion,
			models.FeedbackBug,
		)),
		rule.Field(&f.Message, rule.Required, rule.Min(3), rule.Max(4000)),
		rule.Field(&f.WorkspaceID, rule.Min(1)),
		rule.Field(&f.PagePath, rule.Max(500)),
	)
}

func Store(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if user == nil {
		return web.Abort(http.StatusUnauthorized)
	}

	form, err := r.Validate[feedbackForm]()
	if err != nil {
		return web.Fail(err)
	}
	message := strings.TrimSpace(form.Message)
	if utf8.RuneCountInString(message) < 3 {
		return web.Fail(httperr.Invalid("message", "Escribí al menos 3 caracteres."))
	}

	var (
		workspaceID   *int64
		workspaceName string
		memberRole    string
	)
	if form.WorkspaceID != nil {
		member, err := models.ActiveMember(r, user.ID, *form.WorkspaceID)
		if db.IsNotFound(err) {
			return web.Abort(http.StatusForbidden)
		}
		if err != nil {
			return web.Fail(err)
		}
		workspace, err := model.Find[models.Workspace](r, *form.WorkspaceID)
		if err != nil {
			return web.Fail(err)
		}
		workspaceID = form.WorkspaceID
		workspaceName = workspace.Name
		memberRole = string(member.Role)
	}

	record := models.FeedbackMessage{
		UserID:      user.ID,
		WorkspaceID: workspaceID,
		Category:    form.Category,
		Message:     message,
		PagePath:    normalizePath(form.PagePath),
		MemberRole:  memberRole,
	}
	if err := model.Create(r, &record); err != nil {
		return web.Fail(err)
	}

	if err := mails.SendFeedbackReceived(r, mails.FeedbackReceived{
		CategoryLabel: record.Category.Label(),
		Message:       record.Message,
		UserName:      user.Name,
		UserEmail:     user.Email,
		WorkspaceName: workspaceName,
		MemberRole:    record.MemberRole,
		PagePath:      record.PagePath,
	}); err != nil {
		slog.WarnContext(r, "failed to queue feedback notification email", "feedback_id", record.ID, "err", err)
	}

	return web.Back()
}

func normalizePath(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if parsed, err := url.Parse(raw); err == nil && parsed.Path != "" {
		raw = parsed.Path
	}
	if !strings.HasPrefix(raw, "/") {
		return ""
	}
	if len(raw) > 255 {
		return truncateUTF8(raw, 255)
	}
	return raw
}

func truncateUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	for maxBytes > 0 && !utf8.RuneStart(s[maxBytes]) {
		maxBytes--
	}
	return s[:maxBytes]
}
