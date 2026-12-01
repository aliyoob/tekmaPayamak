// Package money defines the monetary type used everywhere in the backend.
//
// All amounts are stored and computed in Iranian rial (IRR) as int64.
// Upstream providers (e.g. PishgamRayan GetCredit) report rial too.
// Toman (= 10 rial) is a presentation concern for the UI only.
package money

import (
	"errors"
	"math"
	"strconv"
)

// Rial is an amount in Iranian rial.
type Rial int64

// ErrOverflow is returned when an arithmetic result does not fit in int64.
var ErrOverflow = errors.New("money: overflow")

// Toman returns the amount in toman, truncated toward zero.
func (r Rial) Toman() int64 { return int64(r) / 10 }

// String formats the amount as a plain integer with an IRR suffix.
func (r Rial) String() string { return strconv.FormatInt(int64(r), 10) + " IRR" }

// Add returns r+o or ErrOverflow.
func (r Rial) Add(o Rial) (Rial, error) {
	if (o > 0 && r > math.MaxInt64-o) || (o < 0 && r < math.MinInt64-o) {
		return 0, ErrOverflow
	}
	return r + o, nil
}

// Mul returns r*n or ErrOverflow. Used for price-per-part × parts × recipients.
func (r Rial) Mul(n int64) (Rial, error) {
	if r == 0 || n == 0 {
		return 0, nil
	}
	res := int64(r) * n
	if res/n != int64(r) || (int64(r) == -1 && n == math.MinInt64) || (n == -1 && int64(r) == math.MinInt64) {
		return 0, ErrOverflow
	}
	return Rial(res), nil
}

// ApplyBasisPoints returns r × bp / 10000, rounded half away from zero.
// Example: 10% VAT = ApplyBasisPoints(1000).
func (r Rial) ApplyBasisPoints(bp int64) (Rial, error) {
	p, err := r.Mul(bp)
	if err != nil {
		return 0, err
	}
	q, rem := int64(p)/10000, int64(p)%10000
	if rem >= 5000 {
		q++
	} else if rem <= -5000 {
		q--
	}
	return Rial(q), nil
}
