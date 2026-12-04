package money

import (
	"math/big"
	"testing"
)

func TestAmountPlus(t *testing.T) {
	cases := []struct {
		name string
		a, b Amount
		want Amount
	}{
		{"both official", Amount{100, Official}, Amount{250, Official}, Amount{350, Official}},
		{"a forecast weakens the sum", Amount{100, Official}, Amount{250, Forecast}, Amount{350, Forecast}},
		{"unknown is the weakest", Amount{100, Forecast}, Amount{0, Unknown}, Amount{100, Unknown}},
		{"a negative amount", Amount{100, Official}, Amount{-250, Official}, Amount{-150, Official}},
	}

	for _, c := range cases {
		if got := c.a.Plus(c.b); got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestShortText(t *testing.T) {
	cases := []struct {
		a    Amount
		want string
	}{
		{Amount{160000, Official}, "1 600"},
		{Amount{159984, Official}, "1 599.84"},
		{Amount{160000, Forecast}, "~1 600"},
		{Amount{0, Official}, "0"},
		{Amount{100, Unknown}, "n/a"},
	}

	for _, c := range cases {
		if got := ShortText(c.a); got != c.want {
			t.Errorf("ShortText(%+v) = %q, want %q", c.a, got, c.want)
		}
	}
}

func TestWholePLN(t *testing.T) {
	cases := map[int64]int64{149: 100, 150: 200, 175802: 175800, 175850: 175900, -150: -200}

	for g, want := range cases {
		if got := WholePLN(g); got != want {
			t.Errorf("WholePLN(%d) = %d, want %d", g, got, want)
		}
	}
}

func TestText(t *testing.T) {
	cases := map[int64]string{
		0: "0.00", 5: "0.05", 99999: "999.99", 100000: "1 000.00",
		123456789: "1 234 567.89", -5: "-0.05", -123456789: "-1 234 567.89",
	}

	for g, want := range cases {
		if got := Text(Amount{g, Official}); got != want {
			t.Errorf("Text(%d) = %q, want %q", g, got, want)
		}
	}
}

func TestRoundGrosze(t *testing.T) {
	cases := map[string]int64{
		"10.005": 1001, "10.004": 1000, "-10.005": -1001, "-10.004": -1000,
		"-0.005": -1, "-2.50": -250, "0": 0,
	}

	for in, want := range cases {
		r, _ := new(big.Rat).SetString(in)
		if got := RoundGrosze(r); got != want {
			t.Errorf("RoundGrosze(%s) = %d, want %d", in, got, want)
		}
	}
}

func TestDecimal(t *testing.T) {
	cases := map[int64]string{0: "0.00", 5: "0.05", 150: "1.50", -50: "-0.50", -150: "-1.50", -123456: "-1234.56"}

	for g, want := range cases {
		if got := Decimal(g); got != want {
			t.Errorf("Decimal(%d) = %q, want %q", g, got, want)
		}
	}
}

func TestParse(t *testing.T) {
	good := map[string]int64{"1758": 175800, "830.58": 83058, "830,58": 83058, "0.5": 50, "0": 0}
	bad := []string{"1e3", "1/3", "0x10", "1_000", "-5", "12.345", "9999999999", ""}

	for in, want := range good {
		if got, ok := Parse(in); !ok || got != want {
			t.Errorf("Parse(%q) = %d, %v, want %d, true", in, got, ok, want)
		}
	}
	for _, in := range bad {
		if got, ok := Parse(in); ok {
			t.Errorf("Parse(%q) = %d, true, want not ok", in, got)
		}
	}
}
