package setup_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
	"app/setup"
	"app/tests"
)

func TestSavingAProductAlwaysLeavesALinkBuyersCanOpen(t *testing.T) {
	for name, closed := range map[string]db.Values{
		"revoked": {"active": false},
		"expired": {"expires_at": time.Now().Add(-time.Hour)},
	} {
		t.Run(name, func(t *testing.T) {
			client := tests.New(t)
			ctx := client.Context()
			workspace := client.Create(factories.Workspace.State(factories.Onboarding))
			admin := client.Create(factories.WorkspaceMember.Recycle(workspace), func(m *models.WorkspaceMember) { m.Role = models.RoleAdmin })
			wizard := setup.For(workspace, admin)

			if _, err := wizard.Share(ctx); !errors.Is(err, setup.ErrNothingToShare) {
				t.Fatalf("Share before any step: err = %v, want ErrNothingToShare", err)
			}
			typed := setup.Product{
				Name: "Mate", SKU: "MT-1", UnitCents: new(int64(640_000)),
				Pack: &setup.Pack{Units: 24, Cents: new(int64(520_000))},
			}
			if err := wizard.SaveProduct(ctx, typed); err != nil {
				t.Fatal(err)
			}
			if got, err := wizard.TypedProduct(ctx); err != nil || !reflect.DeepEqual(got, &typed) {
				t.Fatalf("TypedProduct = %+v, %v; want what was saved", got, err)
			}
			first, err := wizard.Share(ctx)
			if err != nil {
				t.Fatal(err)
			}

			link, err := model.Query[models.CatalogLink]().WhereEq("token", first.Token).First(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if err := model.Update(ctx, &link, closed); err != nil {
				t.Fatal(err)
			}
			if _, err := wizard.Share(ctx); !errors.Is(err, setup.ErrNothingToShare) {
				t.Fatalf("Share of a %s link: err = %v, want ErrNothingToShare", name, err)
			}
			if err := wizard.SaveProduct(ctx, typed); err != nil {
				t.Fatal(err)
			}
			again, err := wizard.Share(ctx)
			if err != nil || again.Token == first.Token {
				t.Fatalf("Share after saving again = %+v, %v; want a new link", again, err)
			}
			client.Get("/c/" + again.Token).AssertOK()
		})
	}
}
