package feature_test

import (
	"testing"

	"app/database/factories"
	"app/tests"
)

func TestTheDesignSystemPageIsForSignedInUsers(t *testing.T) {
	client := tests.New(t)

	client.Get("/admin/ui").AssertRedirect("/login")

	user := client.Create(factories.User)
	client.ActingAs(&user).Get("/admin/ui").AssertOK().AssertInertia("DesignSystem")
}
