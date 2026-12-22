// Package clients is the read model of who buys from a workspace, derived
// from the quotes buyers sent. Nothing is stored: a client exists because
// a quote does.
//
// Quotes belong to the same client when they share a phone. Without one
// they are matched by the buyer's name, or else by the client the share
// link was made for. A quote with none of the three names nobody and is
// left out.
package clients

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/db"

	"app/internal/phone"
	"app/models"
)

type Client struct {
	Key          string    `json:"key"`
	Name         string    `json:"name"`
	PhoneDisplay string    `json:"phone_display"`
	WhatsAppURL  string    `json:"whatsapp_url"`
	Orders       int       `json:"orders"`
	LastOrderAt  time.Time `json:"last_order_at"`
	// Totals has one entry per currency the client ordered in, ARS first.
	Totals []Total `json:"totals"`
	// Unpriced counts the orders sent without prices, which no total includes.
	Unpriced int `json:"unpriced"`
}

type Total struct {
	Currency models.Currency `json:"currency"`
	Cents    int64           `json:"cents"`
}

type quoteRow struct {
	CatalogLinkID int64           `db:"catalog_link_id"`
	BuyerName     string          `db:"buyer_name"`
	BuyerPhone    string          `db:"buyer_phone"`
	Currency      models.Currency `db:"currency"`
	TotalCents    int64           `db:"total_cents"`
	CreatedAt     time.Time       `db:"created_at"`
}

type linkRow struct {
	ID          int64   `db:"id"`
	ClientLabel *string `db:"client_label"`
}

// List returns every client of a workspace, the most recent order first.
func List(ctx context.Context, workspaceID int64) ([]Client, error) {
	links, err := db.Table("catalog_links").Select("id", "client_label").
		WhereEq("workspace_id", workspaceID).WhereNotNull("client_label").Get[linkRow](ctx)
	if err != nil {
		return nil, err
	}
	labels := make(map[int64]string, len(links))
	for _, link := range links {
		labels[link.ID] = strings.TrimSpace(*link.ClientLabel)
	}
	quotes, err := db.Table("quote_requests").
		Select("catalog_link_id", "buyer_name", "buyer_phone", "currency", "total_cents", "created_at").
		WhereEq("workspace_id", workspaceID).
		OrderByDesc("created_at").OrderByDesc("id").Get[quoteRow](ctx)
	if err != nil {
		return nil, err
	}
	// Quotes come newest first, so clients are met in the order they are
	// returned and take the latest name they gave.
	out := []Client{}
	index := map[string]int{}
	for _, quote := range quotes {
		name := cmp.Or(strings.TrimSpace(quote.BuyerName), labels[quote.CatalogLinkID])
		key := identity(quote.BuyerPhone, name)
		if key == "" {
			continue
		}
		i, known := index[key]
		if !known {
			i = len(out)
			index[key] = i
			display, link := phone.DisplayAndURL(quote.BuyerPhone)
			out = append(out, Client{
				Key: strconv.Itoa(i), PhoneDisplay: display, WhatsAppURL: link,
				LastOrderAt: quote.CreatedAt, Totals: []Total{},
			})
		}
		out[i].add(name, quote)
	}
	return out, nil
}

// identity is what makes two quotes the same client, "" for nobody.
func identity(rawPhone, name string) string {
	if parsed, err := phone.Parse(rawPhone); err == nil {
		return "phone:" + parsed.Digits()
	}
	if name == "" {
		return ""
	}
	return "name:" + strings.ToLower(strings.Join(strings.Fields(name), " "))
}

func (c *Client) add(name string, quote quoteRow) {
	c.Orders++
	if c.Name == "" {
		c.Name = name
	}
	if quote.TotalCents == 0 {
		c.Unpriced++
		return
	}
	for i := range c.Totals {
		if c.Totals[i].Currency == quote.Currency {
			c.Totals[i].Cents += quote.TotalCents
			return
		}
	}
	c.Totals = append(c.Totals, Total{Currency: quote.Currency, Cents: quote.TotalCents})
	slices.SortFunc(c.Totals, func(a, b Total) int { return cmp.Compare(a.Currency, b.Currency) })
}
