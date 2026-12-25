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

// quoteGroup is the quotes that share a link, buyer name, phone and
// currency. Buyers repeat themselves, so there are far fewer than quotes.
type quoteGroup struct {
	CatalogLinkID int64           `db:"catalog_link_id"`
	ClientLabel   *string         `db:"client_label"`
	BuyerName     string          `db:"buyer_name"`
	BuyerPhone    string          `db:"buyer_phone"`
	Currency      models.Currency `db:"currency"`
	Orders        int             `db:"orders"`
	Unpriced      int             `db:"unpriced"`
	TotalCents    int64           `db:"total_cents"`
	LastOrderAt   time.Time       `db:"last_order_at"`
}

// List returns every client of a workspace, the most recent order first.
func List(ctx context.Context, workspaceID int64) ([]Client, error) {
	groups, err := db.Table("quote_requests").
		LeftJoinOn("catalog_links", func(q *db.Query) *db.Query {
			return q.WhereColumn("catalog_links.id", "=", "quote_requests.catalog_link_id").
				WhereColumn("catalog_links.workspace_id", "=", "quote_requests.workspace_id")
		}).
		Select(
			"quote_requests.catalog_link_id",
			"catalog_links.client_label",
			"quote_requests.buyer_name",
			"quote_requests.buyer_phone",
			"quote_requests.currency",
		).
		SelectRaw("count(*) as orders").
		// Unpriced as [models.QuotePriced] defines it.
		SelectRaw("sum(case when quote_requests.total_cents = 0 then 1 else 0 end) as unpriced").
		SelectRaw("sum(quote_requests.total_cents) as total_cents").
		SelectRaw("max(quote_requests.created_at) as last_order_at").
		WhereEq("quote_requests.workspace_id", workspaceID).
		GroupBy(
			"quote_requests.catalog_link_id",
			"catalog_links.client_label",
			"quote_requests.buyer_name",
			"quote_requests.buyer_phone",
			"quote_requests.currency",
		).
		OrderByRaw("max(quote_requests.created_at) desc, max(quote_requests.id) desc").
		Get[quoteGroup](ctx)
	if err != nil {
		return nil, err
	}
	// Groups come newest first, so clients are met in the order they are
	// returned and take the latest name they gave.
	out := []Client{}
	index := map[string]int{}
	for _, group := range groups {
		name := models.BuyerName(group.BuyerName, group.ClientLabel)
		key := identity(group.BuyerPhone, name)
		if key == "" {
			continue
		}
		i, known := index[key]
		if !known {
			i = len(out)
			index[key] = i
			display, link := phone.DisplayAndURL(group.BuyerPhone)
			out = append(out, Client{
				Key: strconv.Itoa(i), PhoneDisplay: display, WhatsAppURL: link,
				LastOrderAt: group.LastOrderAt, Totals: []Total{},
			})
		}
		out[i].add(name, group)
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

func (c *Client) add(name string, quotes quoteGroup) {
	c.Orders += quotes.Orders
	c.Unpriced += quotes.Unpriced
	if c.Name == "" {
		c.Name = name
	}
	if quotes.Orders == quotes.Unpriced {
		return
	}
	for i := range c.Totals {
		if c.Totals[i].Currency == quotes.Currency {
			c.Totals[i].Cents += quotes.TotalCents
			return
		}
	}
	c.Totals = append(c.Totals, Total{Currency: quotes.Currency, Cents: quotes.TotalCents})
	slices.SortFunc(c.Totals, func(a, b Total) int { return cmp.Compare(a.Currency, b.Currency) })
}
