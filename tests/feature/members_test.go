package feature_test

import (
	"fmt"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/database/factories"
	pricing "app/internal/catalog"
	"app/models"
)

// Member WhatsApp numbers follow the same canonical rule as every other
// saved number (catalog.NormalizePhone): formatted local or international
// input is stored digits-only, and anything the rule rejects — including
// the 7-digit numbers the old regex accepted, which WhatsAppURL could
// never dial — is refused at save time instead of failing silently when
// a quote tries to reach the rep.
func TestMembersWhatsappNumberUsesCanonicalCatalogRule(t *testing.T) {
	client, workspace, base := adminCatalog(t)
	ctx := client.Context()
	person := client.Create(factories.User, func(user *models.User) { user.Email = "canon@example.test" })
	members := base + "/members"

	client.PostJSON(members, map[string]any{
		"email": person.Email, "role": "rep", "active": true, "whatsapp_number": "11 5555-0142",
	}).AssertRedirect(members)
	client.AssertDatabaseHas("workspace_members", db.Values{
		"workspace_id": workspace.ID, "user_id": person.ID, "whatsapp_number": "5491155550142",
	})

	member, err := model.Query[models.WorkspaceMember]().
		WhereEq("user_id", person.ID).WhereEq("workspace_id", workspace.ID).Sole(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if member.WhatsappNumber == nil {
		t.Fatal("stored whatsapp_number is nil, want 5491155550142")
	}
	if _, err := pricing.WhatsAppURL(*member.WhatsappNumber, "hola"); err != nil {
		t.Fatalf("stored number %q does not build a WhatsAppURL: %v", *member.WhatsappNumber, err)
	}
	memberURL := fmt.Sprintf("%s/%d", members, member.ID)
	update := func(whatsapp any) map[string]any {
		return map[string]any{"role": "rep", "active": true, "whatsapp_number": whatsapp}
	}

	// The same number spelled internationally stores the same digits, and
	// a foreign number passes through with only its formatting stripped.
	client.PutJSON(memberURL, update("+54 9 11 5555 0142")).AssertRedirect(members)
	client.AssertDatabaseHas("workspace_members", db.Values{"id": member.ID, "whatsapp_number": "5491155550142"})
	client.PutJSON(memberURL, update("+1 (555) 123-4567")).AssertRedirect(members)
	client.AssertDatabaseHas("workspace_members", db.Values{"id": member.ID, "whatsapp_number": "15551234567"})

	for _, bad := range []string{"1234567", "1234567890123456", "11-5555-0142 int 9", "sin numero"} {
		client.PutJSON(memberURL, update(bad)).AssertUnprocessable().AssertInvalid("whatsapp_number")
	}
	// Rejected saves leave the stored number untouched.
	client.AssertDatabaseHas("workspace_members", db.Values{"id": member.ID, "whatsapp_number": "15551234567"})

	// Blank clears the number; the field stays optional.
	client.PutJSON(memberURL, update(nil)).AssertRedirect(members)
	client.Get(memberURL+"/edit").AssertInertia("Admin/Members").
		AssertProp("member.whatsapp_number", nil)
}
