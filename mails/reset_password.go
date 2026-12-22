package mails

import (
	"context"

	"go.laravel.com/mail"

	"app/models"
)

type ResetPassword struct {
	Name string
	URL  string
}

func (m ResetPassword) Build() mail.Message {
	return mail.Message{
		Subject: "Cambiá tu contraseña de Bulto",
		View:    "mails.reset-password",
		Data:    m,
	}
}

func SendResetLink(ctx context.Context, user models.User, link string) error {
	return mail.To(user).Queue(ctx, ResetPassword{Name: user.Name, URL: link})
}
