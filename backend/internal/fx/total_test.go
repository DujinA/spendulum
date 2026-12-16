package fx_test

import (
	"math/big"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/DujinA/spendulum/backend/internal/fx"
)

func TestATotalIsTheExactSumOfItsConversions(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		amounts := rapid.SliceOfN(rapid.Custom(func(t *rapid.T) *big.Rat { return genRat(t, "amount") }), 0, 9).Draw(t, "amounts")
		cs, want := make([]fx.Conversion, len(amounts)), new(big.Rat)

		for i, a := range amounts {
			cs[i] = fx.Conversion{Amount: a}
			want.Add(want, a)
		}

		if got := fx.Total(cs); got.Amount.Cmp(want) != 0 {
			t.Fatalf("Total = %s, want %s", got.Amount.RatString(), want.RatString())
		}
	})
}

func TestATotalIsProvisionalWhenAnyAmountIsWithTheOldestRateDateAProvisionalOneUses(t *testing.T) {
	one := big.NewRat(1, 1)
	published := fx.Conversion{Amount: one, RateDate: day(t, "2026-01-02")}
	friday := fx.Conversion{Amount: one, RateDate: day(t, "2026-03-06"), Provisional: true}
	thursday := fx.Conversion{Amount: one, RateDate: day(t, "2026-03-05"), Provisional: true}

	for name, tc := range map[string]struct {
		in          []fx.Conversion
		provisional bool
		rateDate    time.Time
	}{
		"nothing":          {nil, false, time.Time{}},
		"one published":    {[]fx.Conversion{published}, false, time.Time{}},
		"two published":    {[]fx.Conversion{published, published}, false, time.Time{}},
		"one provisional":  {[]fx.Conversion{published, friday, published}, true, friday.RateDate},
		"two rate dates":   {[]fx.Conversion{friday, published, thursday}, true, thursday.RateDate},
		"total of a total": {[]fx.Conversion{fx.Total([]fx.Conversion{published}), friday}, true, friday.RateDate},
	} {
		t.Run(name, func(t *testing.T) {
			if got := fx.Total(tc.in); got.Provisional != tc.provisional || !got.RateDate.Equal(tc.rateDate) {
				t.Errorf("Total = %+v, want provisional %v with rate date %v", got, tc.provisional, tc.rateDate)
			}
		})
	}
}

func TestATotalWithAnAmountThatHasNoRateHasNoAmount(t *testing.T) {
	known := fx.Conversion{Amount: big.NewRat(1, 1)}

	if got := fx.Total([]fx.Conversion{known, {}, known}); got.Amount != nil {
		t.Errorf("Total = %s, want no amount", got.Amount.RatString())
	}
}
