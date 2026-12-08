package catalog

import (
	"errors"
	"testing"
)

var (
	unidad = Tier{ID: 1, Label: "Unidad", UnitsPerPack: 1, MinPacks: 6}
	caja   = Tier{ID: 2, Label: "Caja x12", UnitsPerPack: 12, MinPacks: 1}
	bulto  = Tier{ID: 3, Label: "Bulto x48", UnitsPerPack: 48, MinPacks: 2}
)

func TestSnapUnits(t *testing.T) {
	tests := []struct {
		name      string
		tier      Tier
		units     int64
		wantPacks int64
	}{
		{"unit below moq snaps to moq", unidad, 3, 6},
		{"unit above moq kept", unidad, 7, 7},
		{"box exact multiple", caja, 24, 2},
		{"box rounds up partial", caja, 13, 2},
		{"box single unit buys one box", caja, 1, 1},
		{"carton below min packs", bulto, 50, 2},
		{"carton rounds up above min", bulto, 97, 3},
		{"zero request snaps to moq", bulto, 0, 2},
		{"negative request snaps to moq", caja, -5, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.tier.SnapUnits(tt.units)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.wantPacks {
				t.Errorf("packs = %d, want %d", got, tt.wantPacks)
			}
			if units := got * tt.tier.UnitsPerPack; units%tt.tier.UnitsPerPack != 0 || units < tt.tier.MinUnits() {
				t.Errorf("snapped to %d units, violates tier", units)
			}
		})
	}
}

func TestCheckPacks(t *testing.T) {
	tests := []struct {
		name    string
		tier    Tier
		packs   int64
		wantErr error
	}{
		{"meets moq", bulto, 2, nil},
		{"above moq", bulto, 5, nil},
		{"below moq", bulto, 1, ErrBelowMOQ},
		{"zero packs", caja, 0, ErrBelowMOQ},
		{"invalid units per pack", Tier{Label: "Rota", UnitsPerPack: 0, MinPacks: 1}, 1, ErrInvalidTier},
		{"invalid min packs", Tier{Label: "Rota", UnitsPerPack: 12, MinPacks: 0}, 1, ErrInvalidTier},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.tier.CheckPacks(tt.packs); !errors.Is(err, tt.wantErr) {
				t.Errorf("err = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestResolveTier(t *testing.T) {
	tiers := []Tier{unidad, caja, bulto}
	tests := []struct {
		name    string
		id      int64
		want    string
		wantErr error
	}{
		{"unit", 1, "Unidad", nil},
		{"carton", 3, "Bulto x48", nil},
		{"missing", 99, "", ErrTierNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ResolveTier(tiers, tt.id)
			if !errors.Is(err, tt.wantErr) || got.Label != tt.want {
				t.Errorf("got %q, %v; want %q, %v", got.Label, err, tt.want, tt.wantErr)
			}
		})
	}
}
