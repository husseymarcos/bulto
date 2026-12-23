package catalog

import (
	"fmt"
	"strconv"
	"strings"
)

// Order is what the buyer sends to their rep. Reference, when set, lets the
// rep match the message to the logged quote request.
type Order struct {
	Quote     *Quote
	BuyerName string
	BuyerNote string
	Reference string
}

// WhatsAppMessage renders the order as a structured Spanish summary using
// WhatsApp's *bold* markup.
//
// One pass over the lines renders each line and accumulates the order
// total and unit count, in the same order and with the same errors as
// computing Quote.Total() first and rendering second: a subtotal
// overflow or a currency mismatch fails at its line, and a price list
// that hides prices totals as "A cotizar" without the per-line currency
// and sum checks, as Total does.
func (o Order) WhatsAppMessage() (string, error) {
	var b strings.Builder
	// Size the builder once: slack for the header and footer plus
	// every line's identity text and a fixed allowance for its
	// numbers and prices.
	size := 128
	for _, l := range o.Quote.Lines {
		size += len(l.SKU) + len(l.ProductName) + len(l.Tier.Label) + 48
	}
	b.Grow(size)

	b.WriteString("*Nuevo pedido*")
	if name := strings.TrimSpace(o.BuyerName); name != "" {
		b.WriteString(" de ")
		b.WriteString(name)
	}
	b.WriteString("\n")
	if ref := strings.TrimSpace(o.Reference); ref != "" {
		b.WriteString("Ref: ")
		b.WriteString(ref)
		b.WriteString("\n")
	}

	cur := o.Quote.PriceList.Currency
	hiddenList := !o.Quote.PriceList.ShowPrices
	var totalCents, totalUnits int64
	for i, l := range o.Quote.Lines {
		sub, err := l.Subtotal()
		if err != nil {
			return "", err
		}
		units := l.Units()
		totalUnits += units
		if !hiddenList {
			if sub.Hidden || sub.UnitPrice.Currency != cur {
				return "", fmt.Errorf("%s: %w", l.SKU, ErrCurrencyMismatch)
			}
			cents, err := addCents(totalCents, sub.UnitPrice.Cents)
			if err != nil {
				return "", err
			}
			totalCents = cents
		}
		b.WriteString("\n")
		appendInt(&b, int64(i+1))
		b.WriteString(". *")
		b.WriteString(l.SKU)
		b.WriteString("* · ")
		b.WriteString(l.ProductName)
		b.WriteString("\n   ")
		appendInt(&b, l.Packs)
		b.WriteString(" × ")
		b.WriteString(l.Tier.Label)
		b.WriteString(" = ")
		appendInt(&b, units)
		b.WriteString(" u.\n")
		if l.Price.Hidden {
			b.WriteString("   Precio: a cotizar\n")
		} else {
			b.WriteString("   ")
			if l.PackPrice != nil {
				b.WriteString(Price{UnitPrice: *l.PackPrice}.String())
				b.WriteString(" por pack · Subtotal: ")
			} else {
				b.WriteString(l.Price.String())
				b.WriteString(" c/u · Subtotal: ")
			}
			b.WriteString(sub.String())
			b.WriteString("\n")
		}
	}
	b.WriteString("\nTotal unidades: ")
	appendInt(&b, totalUnits)
	b.WriteString("\n*Total: ")
	if hiddenList {
		b.WriteString("A cotizar")
	} else {
		b.WriteString(Price{UnitPrice: Money{Cents: totalCents, Currency: cur}}.String())
	}
	b.WriteString("*\n")
	if note := strings.TrimSpace(o.BuyerNote); note != "" {
		b.WriteString("\nNota: ")
		b.WriteString(note)
		b.WriteString("\n")
	}
	return b.String(), nil
}

func appendInt(b *strings.Builder, v int64) {
	var tmp [20]byte
	b.Write(strconv.AppendInt(tmp[:0], v, 10))
}
