package devcore

import (
	"context"
	"errors"
	"math"
	"testing"

	"tekmapayamak/internal/billing"
	"tekmapayamak/internal/platform/money"
)

func TestPricerQuote(t *testing.T) {
	ctx := context.Background()
	p := DefaultPricer()
	q, err := p.Quote(ctx, nil, billing.QuoteRequest{Channel: billing.ChannelSMS, Parts: 3})
	if err != nil {
		t.Fatal(err)
	}
	want := billing.Quote{UnitNet: 1000, Charge: billing.Charge{Net: 3000, VAT: 300, Levy: 120},
		PriceListID: PriceListID, Cost: 1800}
	if q != want {
		t.Fatalf("Quote = %+v, want %+v", q, want)
	}
	if q.Charge.Gross() != 3420 {
		t.Fatalf("gross = %d", q.Charge.Gross())
	}

	// Rounding half away from zero: 15 × 5% = 0.75 → 1.
	odd := Pricer{UnitNet: 15, VATBasisPoints: 500}
	if q, err := odd.Quote(ctx, nil, billing.QuoteRequest{Channel: billing.ChannelOTP, Parts: 1}); err != nil || q.Charge.VAT != 1 {
		t.Fatalf("odd Quote = %+v, %v", q, err)
	}

	for name, tc := range map[string]struct {
		p Pricer
		r billing.QuoteRequest
	}{
		"zero parts":       {p, billing.QuoteRequest{Channel: billing.ChannelSMS}},
		"no price channel": {Pricer{UnitNet: 1, NoPriceChannels: []billing.Channel{billing.ChannelVoiceTTS}}, billing.QuoteRequest{Channel: billing.ChannelVoiceTTS, Parts: 1}},
		"zero tariff":      {Pricer{}, billing.QuoteRequest{Channel: billing.ChannelSMS, Parts: 1}},
	} {
		if _, err := tc.p.Quote(ctx, nil, tc.r); !errors.Is(err, billing.ErrNoPrice) {
			t.Errorf("%s: Quote = %v, want ErrNoPrice", name, err)
		}
	}
	huge := Pricer{UnitNet: money.Rial(math.MaxInt64 / 2)}
	if _, err := huge.Quote(ctx, nil, billing.QuoteRequest{Channel: billing.ChannelSMS, Parts: 3}); !errors.Is(err, money.ErrOverflow) {
		t.Fatalf("overflow Quote = %v", err)
	}
}
