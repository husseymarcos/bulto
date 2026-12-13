package mails

import (
	"context"
	"fmt"
	"os"
	"strings"

	"go.laravel.com/mail"
)

type FeedbackReceived struct {
	CategoryLabel string
	Message       string
	UserName      string
	UserEmail     string
	WorkspaceName string
	MemberRole    string
	PagePath      string
}

func (m FeedbackReceived) Build() mail.Message {
	return mail.Message{
		Subject: fmt.Sprintf("[Bulto · %s] %s", m.CategoryLabel, m.UserName),
		ReplyTo: []mail.Address{mail.Addr(m.UserEmail, m.UserName)},
		View:    "mails.feedback-received",
		Data:    m,
	}
}

// SendFeedbackReceived queues a notification to FEEDBACK_TO_EMAIL when set.
// Messages are always persisted in feedback_messages first, so leaving the
// recipient unset stays a valid no-op in local or staging environments.
func SendFeedbackReceived(ctx context.Context, m FeedbackReceived) error {
	to := strings.TrimSpace(os.Getenv("FEEDBACK_TO_EMAIL"))
	if to == "" {
		return nil
	}
	return mail.To(mail.Addr(to)).Queue(ctx, m)
}
