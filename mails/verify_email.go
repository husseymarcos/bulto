package mails

import (
	"context"

	"go.laravel.com/auth"
	"go.laravel.com/mail"
	"go.laravel.com/web"

	"app/models"
)

type VerifyEmail struct {
	Name string
	URL  string
}

func (m VerifyEmail) Build() mail.Message {
	return mail.Message{
		Subject: "Confirmá tu email en Bulto",
		View:    "mails.verify-email",
		Data:    m,
	}
}

func SendVerificationLink(r *web.Request, user *models.User) error {
	return auth.SendVerificationLinkWith(r, user, func(ctx context.Context, user *models.User, link string) error {
		return mail.To(user).Queue(ctx, VerifyEmail{Name: user.Name, URL: link})
	})
}
