package seeders

import (
	"context"
	"fmt"
	"math/rand/v2"
	"time"

	"go.laravel.com/model"

	"app/catalogwrite"
	"app/database/factories"
	"app/models"
)

const demoDays = 60

type demoProduct struct {
	category string
	name     string
	cents    int64
}

var demoCatalog = []demoProduct{
	{"Ferretería", "Tornillo autoperforante 8x1\"", 45_00},
	{"Ferretería", "Cinta de teflón 1/2\"", 380_00},
	{"Ferretería", "Precinto plástico 200 mm", 1_250_00},
	{"Ferretería", "Guante de nitrilo talle M", 2_100_00},
	{"Limpieza", "Lavandina concentrada 1 L", 890_00},
	{"Limpieza", "Detergente neutro 750 ml", 1_150_00},
	{"Limpieza", "Esponja doble uso", 320_00},
	{"Limpieza", "Bolsa de residuos 60x90", 2_800_00},
	{"Bazar", "Vaso térmico 350 ml", 4_500_00},
	{"Bazar", "Set de cubiertos x24", 12_900_00},
	{"Bazar", "Taper hermético 1,5 L", 3_200_00},
	{"Librería", "Resma A4 75 g", 7_800_00},
	{"Librería", "Birome azul trazo medio", 290_00},
	{"Librería", "Cuaderno tapa dura 84 hojas", 2_450_00},
	{"Librería", "Cinta adhesiva 48 mm", 1_390_00},
	{"Librería", "Marcador permanente negro", 980_00},
}

// demo fills a development database with a wholesaler, its reps, a priced
// catalog and two months of buyer activity, so every dashboard has data.
// Sign in as admin@bulto.test or vendedor@bulto.test with "password".
func demo(ctx context.Context) error {
	rng := rand.New(rand.NewPCG(7, 42))
	now := time.Now()

	workspace, err := factories.Workspace.Create(ctx, func(w *models.Workspace) {
		w.Name = "Distribuidora Andina"
		w.Slug = "distribuidora-andina"
		w.WhatsappDefault = new("5491155550000")
	})
	if err != nil {
		return err
	}

	members := make([]models.WorkspaceMember, 0, 3)
	for _, person := range []struct {
		name, email string
		role        models.Role
	}{
		{"Ana Admin", "admin@bulto.test", models.RoleAdmin},
		{"Valentina Vendedora", "vendedor@bulto.test", models.RoleRep},
		{"Bruno Ruiz", "bruno@bulto.test", models.RoleRep},
	} {
		user, err := factories.User.Create(ctx, func(u *models.User) {
			u.Name = person.name
			u.Email = person.email
		})
		if err != nil {
			return err
		}
		member, err := factories.WorkspaceMember.Create(ctx, func(m *models.WorkspaceMember) {
			m.WorkspaceID = workspace.ID
			m.Workspace = &workspace
			m.UserID = user.ID
			m.User = &user
			m.Role = person.role
		})
		if err != nil {
			return err
		}
		members = append(members, member)
	}

	wholesale := models.PriceList{WorkspaceID: workspace.ID, Name: "Mayorista", Currency: models.ARS, ShowPrices: true, IsDefault: true}
	retail := models.PriceList{WorkspaceID: workspace.ID, Name: "Revendedores", Currency: models.ARS, ShowPrices: true}
	for _, list := range []*models.PriceList{&wholesale, &retail} {
		if err := model.Create(ctx, list); err != nil {
			return err
		}
	}

	categories := map[string]int64{}
	type priced struct {
		product models.Product
		tiers   []models.PackagingTier
		cents   int64
	}
	catalog := make([]priced, 0, len(demoCatalog))
	for i, entry := range demoCatalog {
		if _, ok := categories[entry.category]; !ok {
			category := models.Category{WorkspaceID: workspace.ID, Name: entry.category, Slug: catalogwrite.Slug(entry.category), SortOrder: int64(len(categories))}
			if err := model.Create(ctx, &category); err != nil {
				return err
			}
			categories[entry.category] = category.ID
		}

		stock := models.InStock
		switch i % 7 {
		case 3:
			stock = models.LowStock
		case 6:
			stock = models.OutOfStock
		}
		product := models.Product{
			WorkspaceID: workspace.ID, CategoryID: new(categories[entry.category]),
			SKU: fmt.Sprintf("AND-%03d", i+1), Name: entry.name, StockStatus: stock, Active: true, SortOrder: int64(i),
		}
		if err := model.Create(ctx, &product); err != nil {
			return err
		}
		if err := attachDemoImage(ctx, product); err != nil {
			return err
		}

		item := priced{product: product, cents: entry.cents}
		for order, tier := range []struct {
			label       string
			units, mins int64
			discount    int64
		}{{"Unidad", 1, 6, 100}, {"Caja x12", 12, 1, 92}, {"Bulto x48", 48, 1, 85}} {
			packaging := models.PackagingTier{
				WorkspaceID: workspace.ID, ProductID: product.ID, Label: tier.label,
				UnitsPerPack: tier.units, MinPacks: tier.mins, SortOrder: int64(order),
			}
			if err := model.Create(ctx, &packaging); err != nil {
				return err
			}
			item.tiers = append(item.tiers, packaging)
			for list, markup := range map[int64]int64{wholesale.ID: 100, retail.ID: 125} {
				price := models.PriceListItem{
					WorkspaceID: workspace.ID, PriceListID: list, PackagingTierID: packaging.ID,
					UnitPriceCents: entry.cents * tier.discount / 100 * markup / 100,
				}
				if err := model.Create(ctx, &price); err != nil {
					return err
				}
			}
		}
		catalog = append(catalog, item)
	}

	links := make([]models.CatalogLink, 0, 5)
	for i, spec := range []struct {
		member int
		title  string
		client string
	}{
		{0, "Catálogo general", ""},
		{1, "Ferreterías zona sur", "Ferretería El Tornillo"},
		{1, "Kioscos y almacenes", "Almacén Don Pepe"},
		{2, "Librerías escolares", "Librería Arcoíris"},
		{2, "Mayoristas del interior", "Distribuidora Cuyo"},
	} {
		link := models.CatalogLink{
			WorkspaceID: workspace.ID, CreatedByMemberID: members[spec.member].ID, PriceListID: wholesale.ID,
			Token: fmt.Sprintf("demo-%d-%08x", i+1, rng.Uint32()), Title: spec.title,
			Scope: models.ScopeFull, Active: true, CreatedAt: now.AddDate(0, 0, -demoDays-5),
		}
		if spec.client != "" {
			link.ClientLabel = new(spec.client)
		}
		if spec.member == 2 {
			link.PriceListID = retail.ID
		}
		if err := model.Create(ctx, &link); err != nil {
			return err
		}
		links = append(links, link)
	}

	buyers := []string{"Martín Gómez", "Lucía Fernández", "Carlos Pérez", "Sofía López", "Diego Martínez", "Julieta Romero", "Pablo Sosa", "Camila Torres"}
	events := []models.CatalogEvent{}
	for daysAgo := demoDays; daysAgo >= 0; daysAgo-- {
		day := now.AddDate(0, 0, -daysAgo)
		growth := 1 + float64(demoDays-daysAgo)/float64(demoDays)
		for _, link := range links {
			sessions := int(float64(rng.IntN(4)) * growth)
			for s := range sessions {
				session := fmt.Sprintf("%d-%d-%d-%d", link.ID, daysAgo, s, rng.Uint32())
				at := day.Add(-time.Duration(10+rng.IntN(10*60)) * time.Minute)
				events = append(events, catalogEvent(workspace.ID, link.ID, nil, models.EventLinkOpen, session, at))
				for range 1 + rng.IntN(5) {
					product := catalog[rng.IntN(len(catalog))].product
					events = append(events, catalogEvent(workspace.ID, link.ID, &product.ID, models.EventProductView, session, at.Add(time.Duration(rng.IntN(300))*time.Second)))
				}
				if rng.IntN(5) == 0 {
					events = append(events, catalogEvent(workspace.ID, link.ID, nil, models.EventSearch, session, at.Add(time.Minute)))
				}
			}

			if rng.Float64() > 0.3*growth {
				continue
			}
			items := []models.QuoteItem{}
			var total int64
			for range 1 + rng.IntN(4) {
				entry := catalog[rng.IntN(len(catalog))]
				tier := entry.tiers[1+rng.IntN(2)]
				packs := int64(1 + rng.IntN(10))
				unit := entry.cents * 90 / 100
				line := unit * tier.UnitsPerPack * packs
				total += line
				items = append(items, models.QuoteItem{
					ProductID: entry.product.ID, PackagingTierID: tier.ID, SKU: entry.product.SKU, Name: entry.product.Name,
					TierLabel: tier.Label, UnitsPerPack: tier.UnitsPerPack, Packs: packs, UnitPriceCents: unit, LineTotalCents: line,
				})
			}
			status := models.QuoteNew
			switch {
			case daysAgo > 14 || rng.IntN(3) == 0:
				status = models.QuoteClosed
			case daysAgo > 3:
				status = models.QuoteContacted
			}
			at := day.Add(-time.Duration(rng.IntN(8*60)) * time.Minute)
			quote := models.QuoteRequest{
				WorkspaceID: workspace.ID, CatalogLinkID: link.ID, RepMemberID: link.CreatedByMemberID,
				BuyerName: buyers[rng.IntN(len(buyers))], BuyerPhone: fmt.Sprintf("54911%08d", rng.IntN(100_000_000)),
				Currency: models.ARS, TotalCents: total, Status: status, CreatedAt: at, UpdatedAt: at,
			}
			quote.Items.V = items
			if err := model.Create(ctx, &quote); err != nil {
				return err
			}
		}
	}

	return model.InsertMany(ctx, events)
}

func catalogEvent(workspaceID, linkID int64, productID *int64, kind models.EventType, session string, at time.Time) models.CatalogEvent {
	event := models.CatalogEvent{
		WorkspaceID: workspaceID, CatalogLinkID: linkID, ProductID: productID,
		EventType: kind, SessionHash: session, OccurredAt: at,
	}
	event.Metadata.V = map[string]string{}
	return event
}
