package devcore

import (
	"context"
	"fmt"
	"slices"

	"tekmapayamak/internal/billing"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/money"
)

// PriceListID is the Quote.PriceListID every devcore quote carries.
const PriceListID = "devcore-default"

// Pricer implements billing.Pricer with one flat tariff for every tenant,
// operator, encoding and line class:
//
//	Net  = UnitNet × Parts
//	VAT  = Net × VATBasisPoints / 10000 (rounded half away from zero)
//	Levy = LevyPerPart × Parts
//	Cost = CostPerPart × Parts
//
// Channels listed in NoPriceChannels (and Parts < 1) get billing.ErrNoPrice.
type Pricer struct {
	UnitNet         money.Rial
	VATBasisPoints  int64
	LevyPerPart     money.Rial
	CostPerPart     money.Rial
	NoPriceChannels []billing.Channel
}

var _ billing.Pricer = Pricer{}

// DefaultPricer: 1000 rial net per part, 10% VAT, 40 rial levy per part,
// 600 rial purchase cost per part.
func DefaultPricer() Pricer {
	return Pricer{UnitNet: 1000, VATBasisPoints: 1000, LevyPerPart: 40, CostPerPart: 600}
}

// Quote implements billing.Pricer. It never touches the database.
func (p Pricer) Quote(_ context.Context, _ db.Querier, r billing.QuoteRequest) (billing.Quote, error) {
	if r.Parts < 1 {
		return billing.Quote{}, fmt.Errorf("%w: parts must be >= 1", billing.ErrNoPrice)
	}
	if slices.Contains(p.NoPriceChannels, r.Channel) {
		return billing.Quote{}, fmt.Errorf("%w: channel %s", billing.ErrNoPrice, r.Channel)
	}
	parts := int64(r.Parts)
	net, err := p.UnitNet.Mul(parts)
	if err != nil {
		return billing.Quote{}, err
	}
	vat, err := net.ApplyBasisPoints(p.VATBasisPoints)
	if err != nil {
		return billing.Quote{}, err
	}
	levy, err := p.LevyPerPart.Mul(parts)
	if err != nil {
		return billing.Quote{}, err
	}
	cost, err := p.CostPerPart.Mul(parts)
	if err != nil {
		return billing.Quote{}, err
	}
	c := billing.Charge{Net: net, VAT: vat, Levy: levy}
	if _, err := gross(c); err != nil {
		// A zero tariff would make every hold fail; refuse to price instead.
		return billing.Quote{}, fmt.Errorf("%w: tariff yields no positive charge", billing.ErrNoPrice)
	}
	return billing.Quote{UnitNet: p.UnitNet, Charge: c, PriceListID: PriceListID, Cost: cost}, nil
}
