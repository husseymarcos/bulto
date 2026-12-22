package catalog

import "testing"

func TestParsePriceText(t *testing.T) {
	tests := []struct {
		name    string
		text    string
		cents   int64
		present bool
		wantErr bool
	}{
		{"issue example plain cents", "266,80", 26680, true, false},
		{"issue example dollar prefix", "$ 266,80", 26680, true, false},
		{"latam grouped", "1.234,56", 123456, true, false},
		{"us grouped", "1,234.56", 123456, true, false},
		{"latam dollar prefix", "$ 1.234,56", 123456, true, false},
		{"us dollar prefix", "US$ 1,234.56", 123456, true, false},
		{"plain integer", "850", 85000, true, false},
		{"zero", "0,00", 0, true, false},
		{"one decimal digit latam", "12,5", 1250, true, false},
		{"one decimal digit us", "12.5", 1250, true, false},
		{"latam thousands no cents", "1.234", 123400, true, false},
		{"us thousands no cents", "1,234", 123400, true, false},
		{"multi groups latam", "1.234.567,89", 123456789, true, false},
		{"multi groups us", "1,234,567.89", 123456789, true, false},
		{"us dollar prefix no space", "US$12.50", 1250, true, false},
		{"lowercase us dollar prefix", "us$ 0,99", 99, true, false},
		{"dollar thousands no cents", "$1.234", 123400, true, false},
		{"repeated separator thousands", "1.234.567", 123456700, true, false},
		{"repeated separator bad last group", "1.234.56", 0, false, true},
		{"lone comma three digits short int is thousands", "12,345", 1234500, true, false},
		{"grouped tail three digits is too many decimals", "1.234,567", 0, false, true},
		{"us bad grouping after first group", "1,23.45", 0, false, true},
		{"latam bad grouping after first group", "12.34,56", 0, false, true},
		{"leading comma", ",50", 0, false, true},
		{"trailing comma", "12,", 0, false, true},
		{"one decimal digit zero", "0,5", 50, true, false},
		{"grouped billions", "999.999.999,99", 99999999999, true, false},
		{"max int64 cents", "92233720368547758,07", 9223372036854775807, true, false},
		{"one cent over max int64", "92233720368547758,08", 0, false, true},
		{"leading zeros", "000850", 85000, true, false},
		{"many leading zeros", "00000000000000000000850", 85000, true, false},
		{"negative after dollar prefix", "$ -3,50", 0, false, true},
		{"long s in prefix", "uſ$ 12,50", 0, false, true},
		{"long s prefix only", "uſ$", 0, false, true},
		{"empty", "  ", 0, false, false},
		{"negative", "-3,50", 0, false, true},
		{"three decimals latam long int", "1234,567", 0, false, true},
		{"letters", "abc", 0, false, true},
		{"bad grouping", "1.23,45", 0, false, true},
		{"overflow", "99999999999999999999,99", 0, false, true},
		{"prefix only", "$", 0, false, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			cents, present, err := ParsePriceText(test.text)
			if test.wantErr {
				if err == nil {
					t.Fatalf("ParsePriceText(%q) = %d, want error", test.text, cents)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParsePriceText(%q) error: %v", test.text, err)
			}
			if present != test.present || cents != test.cents {
				t.Fatalf("ParsePriceText(%q) = %d, %v; want %d, %v", test.text, cents, present, test.cents, test.present)
			}
		})
	}
}

func TestParsePriceTextErrorMessages(t *testing.T) {
	tests := []struct {
		text    string
		wantErr string
	}{
		{"-3,50", `price "-3,50" must not be negative`},
		{"$", `price "$" has no amount`},
		{"US$", `price "US$" has no amount`},
		{"abc", `price "abc": not a number`},
		{",50", `price ",50": not a number`},
		{"1.23,45", `price "1.23,45": invalid grouping`},
		{"1.234.56", `price "1.234.56": invalid grouping`},
		{"1234,567", `price "1234,567": more than two decimal digits`},
		{"92233720368547758,08", `price "92233720368547758,08" is out of range`},
	}
	for _, test := range tests {
		_, _, err := ParsePriceText(test.text)
		if err == nil || err.Error() != test.wantErr {
			t.Fatalf("ParsePriceText(%q) error = %v, want %q", test.text, err, test.wantErr)
		}
	}
}

func TestParsePriceNumber(t *testing.T) {
	tests := []struct {
		text string
		want int64
	}{
		{"19.99", 1999}, {"12.125", 1213}, {"12.124", 1212}, {"850", 85000},
		{"0.1", 10}, {"0.005", 1}, {"9.999", 1000}, {"1234567.5", 123456750},
	}
	for _, test := range tests {
		got, err := ParsePriceNumber(test.text)
		if err != nil || got != test.want {
			t.Errorf("ParsePriceNumber(%q) = %d, %v, want %d", test.text, got, err, test.want)
		}
	}
	for _, text := range []string{"-3.5", "92233720368547758.08", "99999999999999999999"} {
		if _, err := ParsePriceNumber(text); err == nil {
			t.Errorf("ParsePriceNumber(%q) succeeded, want an error", text)
		}
	}
}
