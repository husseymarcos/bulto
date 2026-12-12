package factories

import (
	"time"

	"go.laravel.com/factory"

	"app/models"
)

var Workspace = factory.New(func(fake *factory.Faker) models.Workspace {
	return models.Workspace{
		Name:            fake.Company(),
		Slug:            fake.Unique().Slug(),
		DefaultCurrency: models.ARS,
		OnboardedAt:     new(time.Now()),
	}
})

// Onboarding leaves a workspace in the setup wizard, as a fresh sign-up is.
func Onboarding(_ *factory.Faker, workspace *models.Workspace) {
	workspace.OnboardedAt = nil
}

// WorkspaceMember makes an active rep in a workspace of its own.
var WorkspaceMember = factory.New(func(fake *factory.Faker) models.WorkspaceMember {
	return models.WorkspaceMember{
		Role:           models.RoleRep,
		WhatsappNumber: new(fake.PhoneNumber()),
		Active:         true,
	}
}).For("workspace", Workspace).For("user", User)

func Admin(_ *factory.Faker, member *models.WorkspaceMember) {
	member.Role = models.RoleAdmin
}

func Inactive(_ *factory.Faker, member *models.WorkspaceMember) {
	member.Active = false
}
