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
