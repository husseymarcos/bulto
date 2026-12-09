package feature_test

import (
	"fmt"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
	"app/tests"
)

func TestGuestsAreSentToLoginAndSignedInUsersSkipIt(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	client.Get("/admin").AssertRedirect("/login")
	client.Get("/login").AssertOK().AssertInertia("Auth/Login")
	client.Get("/register").AssertOK().AssertInertia("Auth/Register")

	client.ActingAs(&user).Get("/login").AssertRedirect("/admin")
}

func TestUsersLogInAndOut(t *testing.T) {
	client := tests.New(t)
	client.Create(factories.User, func(user *models.User) { user.Email = "ana@example.com" })

	client.PostJSON("/login", map[string]any{"email": "ana@example.com", "password": "wrong"}).
		AssertUnprocessable()
	client.Get("/admin").AssertRedirect("/login")

	client.PostJSON("/login", map[string]any{"email": "ANA@example.com", "password": "password"}).
		AssertRedirect("/admin")
	client.Get("/admin").AssertOK().AssertInertia("Admin/Workspaces").AssertProp("auth.user.email", "ana@example.com")

	client.PostJSON("/logout", nil).AssertRedirect("/login")
	client.Get("/admin").AssertRedirect("/login")
}

func TestRegistrationOpensAnAccountWithItsOwnWorkspace(t *testing.T) {
	client := tests.New(t)
	client.Create(factories.User, func(user *models.User) { user.Email = "taken@example.com" })

	client.PostJSON("/register", map[string]any{
		"name": "Ana", "company": "Distribuidora", "email": "taken@example.com",
		"password": "secret123", "password_confirmation": "secret123",
	}).AssertUnprocessable()
	client.PostJSON("/register", map[string]any{
		"name": "Ana", "company": "Distribuidora", "email": "ana@example.com",
		"password": "secret123", "password_confirmation": "different",
	}).AssertUnprocessable()

	response := client.PostJSON("/register", map[string]any{
		"name": "Ana", "company": "Distribuidora Ñandú", "email": "Ana@Example.com",
		"password": "secret123", "password_confirmation": "secret123",
	})

	user, err := model.Query[models.User]().WhereEq("email", "ana@example.com").First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	member, err := model.Query[models.WorkspaceMember]().WhereEq("user_id", user.ID).With("workspace").First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if member.Role != models.RoleAdmin || !member.Active || member.Workspace.Name != "Distribuidora Ñandú" {
		t.Fatalf("membership = %+v", member)
	}
	response.AssertRedirect(fmt.Sprintf("/admin/%d", member.WorkspaceID))
	client.Get(fmt.Sprintf("/admin/%d", member.WorkspaceID)).AssertOK().AssertInertia("Admin/Dashboard")
	client.AssertDatabaseCount("workspaces", 1).AssertDatabaseHas("users", db.Values{"name": "Ana"})
}
