package billing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/money"
	"tekmapayamak/internal/platform/msisdn"
	"tekmapayamak/internal/platform/smsparts"
	"tekmapayamak/internal/tenant"
)

// Errors of the pricing admin operations.
var (
	ErrPriceListNotFound   = errors.New("billing: price list not found")             // 404
	ErrPriceListExists     = errors.New("billing: price list name exists")           // 409 price_list_exists
	ErrDefaultRequired     = errors.New("billing: a default price list is required") // 409 default_required
	ErrEffectiveFromInPast = errors.New("billing: effectiveFrom in the past")        // 422 effective_from_in_past
	ErrDuplicatePriceItem  = errors.New("billing: duplicate price item")             // 422 duplicate_price_item
	ErrInvalidPriceItem    = errors.New("billing: invalid price item")               // 422 validation_failed
)

// pastTolerance accepts an effectiveFrom slightly in the past (clock skew
// between the panel and the server); such values take effect now.
const pastTolerance = time.Minute

// Wildcard matches any value of an item dimension.
const Wildcard = "any"

// Item is one price (or cost) row: core.yaml PriceItem / ProviderCostItem.
// Unit is unitNet for prices and unitCost for provider costs.
type Item struct {
	Channel   Channel
	Operator  string // any|mci|irancell|rightel|mvno
	Encoding  string // any|gsm7|ucs2
	LineClass string // any|advertising|service|otp
	Unit      money.Rial
}

type itemJSON struct {
	Channel   string `json:"channel"`
	Operator  string `json:"operator"`
	Encoding  string `json:"encoding"`
	LineClass string `json:"lineClass"`
	Unit      int64  `json:"unit"`
}

func encodeItems(items []Item) ([]byte, error) {
	out := make([]itemJSON, len(items))
	for i, it := range items {
		out[i] = itemJSON{string(it.Channel), it.Operator, it.Encoding, it.LineClass, int64(it.Unit)}
	}
	return json.Marshal(out)
}

func decodeItems(raw []byte) ([]Item, error) {
	var in []itemJSON
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, err
	}
	out := make([]Item, len(in))
	for i, it := range in {
		out[i] = Item{Channel(it.Channel), it.Operator, it.Encoding, it.LineClass, money.Rial(it.Unit)}
	}
	return out, nil
}

var (
	validChannels  = map[Channel]bool{ChannelSMS: true, ChannelOTP: true, ChannelVoiceTTS: true, ChannelVoiceFile: true, ChannelVoiceOTP: true, ChannelSmart: true}
	validOperators = map[string]bool{"any": true, "mci": true, "irancell": true, "rightel": true, "mvno": true}
	validEncodings = map[string]bool{"any": true, "gsm7": true, "ucs2": true}
	validClasses   = map[string]bool{"any": true, "advertising": true, "service": true, "otp": true}
)

// ValidateItems checks dimensions and units and that each (channel,
// operator, encoding, lineClass) appears once. It returns the index of the
// first bad item.
func ValidateItems(items []Item) (int, error) {
	if len(items) == 0 {
		return -1, ErrInvalidPriceItem
	}
	seen := map[string]bool{}
	for i, it := range items {
		if !validChannels[it.Channel] || !validOperators[it.Operator] || !validEncodings[it.Encoding] || !validClasses[it.LineClass] || it.Unit < 0 {
			return i, ErrInvalidPriceItem
		}
		k := string(it.Channel) + "|" + it.Operator + "|" + it.Encoding + "|" + it.LineClass
		if seen[k] {
			return i, ErrDuplicatePriceItem
		}
		seen[k] = true
	}
	return -1, nil
}

// match returns the most specific item for the dimensions, or false.
// Specificity weights: operator 4, line class 2, encoding 1, so a row
// naming the operator beats one naming only the class or encoding.
func match(items []Item, ch Channel, op, enc, class string) (Item, bool) {
	best, bestScore := Item{}, -1
	for _, it := range items {
		if it.Channel != ch {
			continue
		}
		score := 0
		switch it.Operator {
		case Wildcard:
		case op:
			score += 4
		default:
			continue
		}
		switch it.LineClass {
		case Wildcard:
		case class:
			score += 2
		default:
			continue
		}
		switch it.Encoding {
		case Wildcard:
		case enc:
			score++
		default:
			continue
		}
		if score > bestScore {
			best, bestScore = it, score
		}
	}
	return best, bestScore >= 0
}

// isSMSChannel: the per-part levy applies to SMS channels only.
func isSMSChannel(c Channel) bool { return c == ChannelSMS || c == ChannelOTP || c == ChannelSmart }

// TaxRate is a system-wide VAT/levy rate (core.yaml TaxRate).
type TaxRate struct {
	ID             string
	EffectiveFrom  time.Time
	VATBasisPoints int
	LevyPerPart    money.Rial
	Note           string
	CreatedBy      string
	CreatedAt      time.Time
}

// PriceListVersion is one immutable version.
type PriceListVersion struct {
	ID            string
	PriceListID   string
	Version       int
	EffectiveFrom time.Time
	Items         []Item
	Note          string
	CreatedBy     string
	CreatedAt     time.Time
}

// PriceList is a list with the versions resolved for an instant.
type PriceList struct {
	ID        string
	Name      string
	IsDefault bool
	CreatedAt time.Time
	UpdatedAt time.Time
	Effective *PriceListVersion // in effect at the instant
	Next      *PriceListVersion // earliest version starting after it
}

// CostVersion is one provider cost version (provider_costs).
type CostVersion struct {
	ID                string
	ProviderAccountID string
	Version           int
	EffectiveFrom     time.Time
	Items             []Item
	Note              string
	CreatedBy         string
	CreatedAt         time.Time
}

// Pricing implements Pricer and the price list, tax rate and provider
// cost admin operations.
type Pricing struct {
	pool    *pgxpool.Pool
	clock   clock.Clock
	tenants tenant.Directory
}

var _ Pricer = (*Pricing)(nil)

// NewPricing returns a Pricing; tenants resolves a tenant's price list.
func NewPricing(pool *pgxpool.Pool, clk clock.Clock, tenants tenant.Directory) *Pricing {
	return &Pricing{pool: pool, clock: clk, tenants: tenants}
}

func (p *Pricing) now() time.Time { return p.clock.Now().UTC() }

// effectiveFrom applies the default (now) and the not-in-the-past rule.
func (p *Pricing) effectiveFrom(t time.Time) (time.Time, error) {
	now := p.now()
	if t.IsZero() {
		return now, nil
	}
	t = t.UTC()
	if t.Before(now.Add(-pastTolerance)) {
		return time.Time{}, ErrEffectiveFromInPast
	}
	if t.Before(now) {
		return now, nil
	}
	return t, nil
}

// ---------------------------------------------------------------- Pricer

// Quote implements Pricer: Net = unitNet × parts; VAT = Net × rate (half
// away from zero); Levy = levyPerPart × parts for SMS channels (sms, otp,
// smart), 0 for voice; Cost = the cheapest matching provider cost × parts
// over the accounts that have an effective cost version (0 when none).
// Without any tax rate VAT and levy are 0.
func (p *Pricing) Quote(ctx context.Context, q db.Querier, r QuoteRequest) (Quote, error) {
	if r.TenantID == "" || r.Parts < 1 {
		return Quote{}, ErrInvalidRequest
	}
	at := r.At
	if at.IsZero() {
		at = p.now()
	}
	t, err := p.tenants.Get(ctx, q, r.TenantID)
	if err != nil {
		return Quote{}, err
	}
	listID := t.PriceListID
	if listID == "" {
		var id uuid.UUID
		err := q.QueryRow(ctx, `SELECT id FROM price_lists WHERE is_default`).Scan(&id)
		if db.IsNotFound(err) {
			return Quote{}, ErrNoPrice
		}
		if err != nil {
			return Quote{}, err
		}
		listID = id.String()
	}
	v, err := p.versionAt(ctx, q, listID, at)
	if errors.Is(err, ErrPriceListNotFound) {
		return Quote{}, ErrNoPrice
	}
	if err != nil {
		return Quote{}, err
	}
	op, enc, class := operatorKey(r.Operator), r.Encoding.String(), string(r.LineClass)
	it, ok := match(v.Items, r.Channel, op, enc, class)
	if !ok {
		return Quote{}, ErrNoPrice
	}
	parts := int64(r.Parts)
	net, err := it.Unit.Mul(parts)
	if err != nil {
		return Quote{}, err
	}
	vatBP, levyPerPart, err := p.taxAt(ctx, q, at)
	if err != nil {
		return Quote{}, err
	}
	vat, err := net.ApplyBasisPoints(int64(vatBP))
	if err != nil {
		return Quote{}, err
	}
	var levy money.Rial
	if isSMSChannel(r.Channel) {
		if levy, err = levyPerPart.Mul(parts); err != nil {
			return Quote{}, err
		}
	}
	cost, err := p.cheapestCost(ctx, q, at, r.Channel, op, enc, class)
	if err != nil {
		return Quote{}, err
	}
	if cost, err = cost.Mul(parts); err != nil {
		return Quote{}, err
	}
	return Quote{UnitNet: it.Unit, Charge: Charge{Net: net, VAT: vat, Levy: levy}, PriceListID: listID, Cost: cost}, nil
}

func operatorKey(o msisdn.Operator) string {
	if o == msisdn.OperatorUnknown {
		return "unknown"
	}
	return o.String()
}

// ProviderCost returns our cost for one recipient's message through a
// specific provider account (after routing), or ErrNoPrice when the
// account has no matching cost item at r.At.
func (p *Pricing) ProviderCost(ctx context.Context, q db.Querier, providerAccountID string, r QuoteRequest) (money.Rial, error) {
	at := r.At
	if at.IsZero() {
		at = p.now()
	}
	v, err := p.costVersionAt(ctx, q, providerAccountID, at)
	if err != nil {
		return 0, err
	}
	it, ok := match(v.Items, r.Channel, operatorKey(r.Operator), r.Encoding.String(), string(r.LineClass))
	if !ok {
		return 0, ErrNoPrice
	}
	return it.Unit.Mul(int64(max(r.Parts, 1)))
}

func (p *Pricing) taxAt(ctx context.Context, q db.Querier, at time.Time) (int, money.Rial, error) {
	var bp int
	var levy int64
	err := q.QueryRow(ctx, `SELECT vat_basis_points, levy_per_part FROM tax_rates WHERE effective_from <= $1
		ORDER BY effective_from DESC, created_at DESC, id DESC LIMIT 1`, at).Scan(&bp, &levy)
	if db.IsNotFound(err) {
		return 0, 0, nil
	}
	return bp, money.Rial(levy), err
}

func (p *Pricing) cheapestCost(ctx context.Context, q db.Querier, at time.Time, ch Channel, op, enc, class string) (money.Rial, error) {
	rows, err := q.Query(ctx, `SELECT DISTINCT ON (provider_account_id) items FROM provider_costs WHERE effective_from <= $1
		ORDER BY provider_account_id, effective_from DESC, version DESC`, at)
	if err != nil {
		return 0, err
	}
	raws, err := pgx.CollectRows(rows, pgx.RowTo[[]byte])
	if err != nil {
		return 0, err
	}
	var best money.Rial
	found := false
	for _, raw := range raws {
		items, err := decodeItems(raw)
		if err != nil {
			return 0, err
		}
		if it, ok := match(items, ch, op, enc, class); ok && (!found || it.Unit < best) {
			best, found = it.Unit, true
		}
	}
	return best, nil
}

// ---------------------------------------------------------------- price lists

const versionCols = `id, price_list_id, version, effective_from, items, coalesce(note, ''), coalesce(created_by::text, ''), created_at`

func scanVersion(row pgx.Row) (PriceListVersion, error) {
	var v PriceListVersion
	var id, lid uuid.UUID
	var raw []byte
	if err := row.Scan(&id, &lid, &v.Version, &v.EffectiveFrom, &raw, &v.Note, &v.CreatedBy, &v.CreatedAt); err != nil {
		return v, err
	}
	items, err := decodeItems(raw)
	if err != nil {
		return v, err
	}
	v.ID, v.PriceListID, v.Items = id.String(), lid.String(), items
	v.EffectiveFrom, v.CreatedAt = v.EffectiveFrom.UTC(), v.CreatedAt.UTC()
	return v, nil
}

func (p *Pricing) versionAt(ctx context.Context, q db.Querier, listID string, at time.Time) (PriceListVersion, error) {
	lid, err := uuid.Parse(listID)
	if err != nil {
		return PriceListVersion{}, ErrPriceListNotFound
	}
	v, err := scanVersion(q.QueryRow(ctx, `SELECT `+versionCols+` FROM price_list_versions
		WHERE price_list_id = $1 AND effective_from <= $2 ORDER BY effective_from DESC, version DESC LIMIT 1`, lid, at))
	if db.IsNotFound(err) {
		return PriceListVersion{}, ErrPriceListNotFound
	}
	return v, err
}

func (p *Pricing) nextAfter(ctx context.Context, q db.Querier, lid uuid.UUID, at time.Time) (*PriceListVersion, error) {
	v, err := scanVersion(q.QueryRow(ctx, `SELECT `+versionCols+` FROM price_list_versions
		WHERE price_list_id = $1 AND effective_from > $2 ORDER BY effective_from, version DESC LIMIT 1`, lid, at))
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &v, nil
}

// PriceListExists reports whether price list id exists.
func (p *Pricing) PriceListExists(ctx context.Context, q db.Querier, id string) (bool, error) {
	lid, err := uuid.Parse(id)
	if err != nil {
		return false, nil
	}
	var ok bool
	err = q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM price_lists WHERE id = $1)`, lid).Scan(&ok)
	return ok, err
}

// GetPriceList returns the list with the version in effect at at and the
// next scheduled one.
func (p *Pricing) GetPriceList(ctx context.Context, q db.Querier, id string, at time.Time) (PriceList, error) {
	lid, err := uuid.Parse(id)
	if err != nil {
		return PriceList{}, ErrPriceListNotFound
	}
	if at.IsZero() {
		at = p.now()
	}
	var pl PriceList
	err = q.QueryRow(ctx, `SELECT name, is_default, created_at, updated_at FROM price_lists WHERE id = $1`, lid).
		Scan(&pl.Name, &pl.IsDefault, &pl.CreatedAt, &pl.UpdatedAt)
	if db.IsNotFound(err) {
		return PriceList{}, ErrPriceListNotFound
	}
	if err != nil {
		return PriceList{}, err
	}
	pl.ID, pl.CreatedAt, pl.UpdatedAt = id, pl.CreatedAt.UTC(), pl.UpdatedAt.UTC()
	if v, err := p.versionAt(ctx, q, id, at); err == nil {
		pl.Effective = &v
	} else if !errors.Is(err, ErrPriceListNotFound) {
		return PriceList{}, err
	}
	if pl.Next, err = p.nextAfter(ctx, q, lid, at); err != nil {
		return PriceList{}, err
	}
	return pl, nil
}

// ListPriceLists returns lists, the default first then by name, resolved
// at now. after is the offset of the next page.
func (p *Pricing) ListPriceLists(ctx context.Context, q db.Querier, search string, limit int, after string) ([]PriceList, string, error) {
	offset := 0
	if after != "" {
		n, err := strconv.Atoi(after)
		if err != nil || n < 0 {
			return nil, "", ErrInvalidRequest
		}
		offset = n
	}
	var like any
	if search = strings.TrimSpace(search); search != "" {
		like = "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(search) + "%"
	}
	rows, err := q.Query(ctx, `SELECT id FROM price_lists WHERE ($1::text IS NULL OR name ILIKE $1)
		ORDER BY is_default DESC, name, id OFFSET $2 LIMIT $3`, like, offset, limit+1)
	if err != nil {
		return nil, "", err
	}
	listIDs, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(listIDs) > limit {
		listIDs = listIDs[:limit]
		next = strconv.Itoa(offset + limit)
	}
	out := make([]PriceList, 0, len(listIDs))
	for _, id := range listIDs {
		pl, err := p.GetPriceList(ctx, q, id.String(), time.Time{})
		if err != nil {
			return nil, "", err
		}
		out = append(out, pl)
	}
	return out, next, nil
}

// CreatePriceList creates a list and its version 1. isDefault (or no
// default existing yet) makes it the default.
func (p *Pricing) CreatePriceList(ctx context.Context, name string, isDefault bool, effectiveFrom time.Time, items []Item, adminID string) (PriceList, error) {
	if _, err := ValidateItems(items); err != nil {
		return PriceList{}, err
	}
	eff, err := p.effectiveFrom(effectiveFrom)
	if err != nil {
		return PriceList{}, err
	}
	raw, err := encodeItems(items)
	if err != nil {
		return PriceList{}, err
	}
	now := p.now()
	id := ids.New()
	var out PriceList
	err = db.WithTx(ctx, p.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `LOCK TABLE price_lists IN SHARE ROW EXCLUSIVE MODE`); err != nil {
			return err
		}
		var hasDefault bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM price_lists WHERE is_default)`).Scan(&hasDefault); err != nil {
			return err
		}
		makeDefault := isDefault || !hasDefault
		if makeDefault {
			if _, err := tx.Exec(ctx, `UPDATE price_lists SET is_default = false, updated_at = $1 WHERE is_default`, now); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `INSERT INTO price_lists (id, name, is_default, created_by, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $5)`, id, strings.TrimSpace(name), makeDefault, nullUUID(adminID), now)
		if db.IsUniqueViolation(err, "price_lists_name_key") {
			return ErrPriceListExists
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO price_list_versions (id, price_list_id, version, effective_from, items, created_by, created_at)
			VALUES ($1, $2, 1, $3, $4, $5, $6)`, ids.New(), id, eff, raw, nullUUID(adminID), now); err != nil {
			return err
		}
		if out, err = p.GetPriceList(ctx, tx, id.String(), now); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "price_list.create", EntityType: "price_list", EntityID: out.ID, After: out})
	})
	return out, err
}

// UpdatePriceList renames a list or makes it the default. isDefault false
// on the current default → ErrDefaultRequired.
func (p *Pricing) UpdatePriceList(ctx context.Context, id string, name *string, isDefault *bool) (PriceList, error) {
	lid, err := uuid.Parse(id)
	if err != nil {
		return PriceList{}, ErrPriceListNotFound
	}
	now := p.now()
	var out PriceList
	err = db.WithTx(ctx, p.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `LOCK TABLE price_lists IN SHARE ROW EXCLUSIVE MODE`); err != nil {
			return err
		}
		before, err := p.GetPriceList(ctx, tx, id, now)
		if err != nil {
			return err
		}
		if isDefault != nil {
			switch {
			case !*isDefault && before.IsDefault:
				return ErrDefaultRequired
			case *isDefault && !before.IsDefault:
				if _, err := tx.Exec(ctx, `UPDATE price_lists SET is_default = false, updated_at = $1 WHERE is_default`, now); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `UPDATE price_lists SET is_default = true, updated_at = $2 WHERE id = $1`, lid, now); err != nil {
					return err
				}
			}
		}
		if name != nil {
			_, err := tx.Exec(ctx, `UPDATE price_lists SET name = $2, updated_at = $3 WHERE id = $1`, lid, strings.TrimSpace(*name), now)
			if db.IsUniqueViolation(err, "price_lists_name_key") {
				return ErrPriceListExists
			}
			if err != nil {
				return err
			}
		}
		if out, err = p.GetPriceList(ctx, tx, id, now); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "price_list.update", EntityType: "price_list", EntityID: id,
			Before: map[string]any{"name": before.Name, "isDefault": before.IsDefault},
			After:  map[string]any{"name": out.Name, "isDefault": out.IsDefault}})
	})
	return out, err
}

// ListVersions returns a list's versions, highest version first. after is
// the version number of the previous page's last item.
func (p *Pricing) ListVersions(ctx context.Context, q db.Querier, id string, limit int, after string) ([]PriceListVersion, string, error) {
	lid, err := uuid.Parse(id)
	if err != nil {
		return nil, "", ErrPriceListNotFound
	}
	if ok, err := p.PriceListExists(ctx, q, id); err != nil || !ok {
		if err == nil {
			err = ErrPriceListNotFound
		}
		return nil, "", err
	}
	below := int64(math.MaxInt32)
	if after != "" {
		n, err := strconv.ParseInt(after, 10, 32)
		if err != nil {
			return nil, "", ErrInvalidRequest
		}
		below = n
	}
	rows, err := q.Query(ctx, `SELECT `+versionCols+` FROM price_list_versions WHERE price_list_id = $1 AND version < $2
		ORDER BY version DESC LIMIT $3`, lid, below, limit+1)
	if err != nil {
		return nil, "", err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (PriceListVersion, error) { return scanVersion(r) })
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > limit {
		out = out[:limit]
		next = strconv.Itoa(out[limit-1].Version)
	}
	return out, next, nil
}

// CreateVersion schedules a new immutable version of a list.
func (p *Pricing) CreateVersion(ctx context.Context, id string, effectiveFrom time.Time, items []Item, note, adminID string) (PriceListVersion, error) {
	lid, err := uuid.Parse(id)
	if err != nil {
		return PriceListVersion{}, ErrPriceListNotFound
	}
	if _, err := ValidateItems(items); err != nil {
		return PriceListVersion{}, err
	}
	eff, err := p.effectiveFrom(effectiveFrom)
	if err != nil {
		return PriceListVersion{}, err
	}
	raw, err := encodeItems(items)
	if err != nil {
		return PriceListVersion{}, err
	}
	now := p.now()
	var out PriceListVersion
	err = db.WithTx(ctx, p.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT id FROM price_lists WHERE id = $1 FOR UPDATE`, lid).Scan(&lid); err != nil {
			if db.IsNotFound(err) {
				return ErrPriceListNotFound
			}
			return err
		}
		vid := ids.New()
		if _, err := tx.Exec(ctx, `INSERT INTO price_list_versions (id, price_list_id, version, effective_from, items, note, created_by, created_at)
			VALUES ($1, $2, (SELECT coalesce(max(version), 0) + 1 FROM price_list_versions WHERE price_list_id = $2), $3, $4, $5, $6, $7)`,
			vid, lid, eff, raw, nullStr(note), nullUUID(adminID), now); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE price_lists SET updated_at = $2 WHERE id = $1`, lid, now); err != nil {
			return err
		}
		if out, err = scanVersion(tx.QueryRow(ctx, `SELECT `+versionCols+` FROM price_list_versions WHERE id = $1`, vid)); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "price_list.version_create", EntityType: "price_list", EntityID: id, After: out})
	})
	return out, err
}

// ---------------------------------------------------------------- tax rates

// CurrentTaxRateID returns the id of the rate in effect now ("" if none).
func (p *Pricing) CurrentTaxRateID(ctx context.Context, q db.Querier) (string, error) {
	var id uuid.UUID
	err := q.QueryRow(ctx, `SELECT id FROM tax_rates WHERE effective_from <= $1 ORDER BY effective_from DESC, created_at DESC, id DESC LIMIT 1`,
		p.now()).Scan(&id)
	if db.IsNotFound(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return id.String(), nil
}

// ListTaxRates returns rates, latest effectiveFrom first. after is
// "<effectiveFrom RFC3339Nano>|<createdAt RFC3339Nano>|<id>".
func (p *Pricing) ListTaxRates(ctx context.Context, q db.Querier, limit int, after string) ([]TaxRate, string, error) {
	var a1, a2, a3 any
	if after != "" {
		parts := strings.Split(after, "|")
		if len(parts) != 3 {
			return nil, "", ErrInvalidRequest
		}
		t1, e1 := time.Parse(time.RFC3339Nano, parts[0])
		t2, e2 := time.Parse(time.RFC3339Nano, parts[1])
		u, e3 := uuid.Parse(parts[2])
		if e1 != nil || e2 != nil || e3 != nil {
			return nil, "", ErrInvalidRequest
		}
		a1, a2, a3 = t1, t2, u
	}
	rows, err := q.Query(ctx, `SELECT id, effective_from, vat_basis_points, levy_per_part, coalesce(note, ''),
			coalesce(created_by::text, ''), created_at
		FROM tax_rates WHERE ($1::timestamptz IS NULL OR (effective_from, created_at, id) < ($1, $2::timestamptz, $3::uuid))
		ORDER BY effective_from DESC, created_at DESC, id DESC LIMIT $4`, a1, a2, a3, limit+1)
	if err != nil {
		return nil, "", err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (TaxRate, error) {
		var t TaxRate
		var id uuid.UUID
		var levy int64
		err := r.Scan(&id, &t.EffectiveFrom, &t.VATBasisPoints, &levy, &t.Note, &t.CreatedBy, &t.CreatedAt)
		t.ID, t.LevyPerPart, t.EffectiveFrom, t.CreatedAt = id.String(), money.Rial(levy), t.EffectiveFrom.UTC(), t.CreatedAt.UTC()
		return t, err
	})
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > limit {
		out = out[:limit]
		l := out[limit-1]
		next = l.EffectiveFrom.Format(time.RFC3339Nano) + "|" + l.CreatedAt.Format(time.RFC3339Nano) + "|" + l.ID
	}
	return out, next, nil
}

// CreateTaxRate schedules a rate.
func (p *Pricing) CreateTaxRate(ctx context.Context, effectiveFrom time.Time, vatBP int, levyPerPart money.Rial, note, adminID string) (TaxRate, error) {
	if vatBP < 0 || vatBP > 10000 || levyPerPart < 0 {
		return TaxRate{}, ErrInvalidRequest
	}
	eff, err := p.effectiveFrom(effectiveFrom)
	if err != nil {
		return TaxRate{}, err
	}
	now := p.now()
	t := TaxRate{ID: ids.NewString(), EffectiveFrom: eff, VATBasisPoints: vatBP, LevyPerPart: levyPerPart, Note: note, CreatedBy: adminID, CreatedAt: now}
	err = db.WithTx(ctx, p.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO tax_rates (id, effective_from, vat_basis_points, levy_per_part, note, created_by, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`, t.ID, eff, vatBP, int64(levyPerPart), nullStr(note), nullUUID(adminID), now); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "tax_rate.create", EntityType: "tax_rate", EntityID: t.ID, After: t})
	})
	return t, err
}

// ---------------------------------------------------------------- provider costs

const costCols = `id, provider_account_id, version, effective_from, items, coalesce(note, ''), coalesce(created_by::text, ''), created_at`

func scanCost(row pgx.Row) (CostVersion, error) {
	var v CostVersion
	var id, aid uuid.UUID
	var raw []byte
	if err := row.Scan(&id, &aid, &v.Version, &v.EffectiveFrom, &raw, &v.Note, &v.CreatedBy, &v.CreatedAt); err != nil {
		return v, err
	}
	items, err := decodeItems(raw)
	if err != nil {
		return v, err
	}
	v.ID, v.ProviderAccountID, v.Items = id.String(), aid.String(), items
	v.EffectiveFrom, v.CreatedAt = v.EffectiveFrom.UTC(), v.CreatedAt.UTC()
	return v, nil
}

func (p *Pricing) costVersionAt(ctx context.Context, q db.Querier, accountID string, at time.Time) (CostVersion, error) {
	aid, err := uuid.Parse(accountID)
	if err != nil {
		return CostVersion{}, ErrNoPrice
	}
	v, err := scanCost(q.QueryRow(ctx, `SELECT `+costCols+` FROM provider_costs WHERE provider_account_id = $1 AND effective_from <= $2
		ORDER BY effective_from DESC, version DESC LIMIT 1`, aid, at))
	if db.IsNotFound(err) {
		return CostVersion{}, ErrNoPrice
	}
	return v, err
}

// ListCostVersions returns an account's cost versions, highest first;
// after is the previous page's last version number.
func (p *Pricing) ListCostVersions(ctx context.Context, q db.Querier, accountID string, limit int, after string) ([]CostVersion, string, error) {
	aid, err := uuid.Parse(accountID)
	if err != nil {
		return nil, "", ErrInvalidRequest
	}
	below := int64(math.MaxInt32)
	if after != "" {
		n, err := strconv.ParseInt(after, 10, 32)
		if err != nil {
			return nil, "", ErrInvalidRequest
		}
		below = n
	}
	rows, err := q.Query(ctx, `SELECT `+costCols+` FROM provider_costs WHERE provider_account_id = $1 AND version < $2
		ORDER BY version DESC LIMIT $3`, aid, below, limit+1)
	if err != nil {
		return nil, "", err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (CostVersion, error) { return scanCost(r) })
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > limit {
		out = out[:limit]
		next = strconv.Itoa(out[limit-1].Version)
	}
	return out, next, nil
}

// CreateCostVersion schedules a cost version for an account (the caller
// checks that the account exists).
func (p *Pricing) CreateCostVersion(ctx context.Context, accountID string, effectiveFrom time.Time, items []Item, note, adminID string) (CostVersion, error) {
	aid, err := uuid.Parse(accountID)
	if err != nil {
		return CostVersion{}, ErrInvalidRequest
	}
	if _, err := ValidateItems(items); err != nil {
		return CostVersion{}, err
	}
	eff, err := p.effectiveFrom(effectiveFrom)
	if err != nil {
		return CostVersion{}, err
	}
	raw, err := encodeItems(items)
	if err != nil {
		return CostVersion{}, err
	}
	now := p.now()
	var out CostVersion
	err = db.WithTx(ctx, p.pool, func(tx pgx.Tx) error {
		// Serialize version numbers per account.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('provider_costs:' || $1))`, aid.String()); err != nil {
			return err
		}
		vid := ids.New()
		if _, err := tx.Exec(ctx, `INSERT INTO provider_costs (id, provider_account_id, version, effective_from, items, note, created_by, created_at)
			VALUES ($1, $2, (SELECT coalesce(max(version), 0) + 1 FROM provider_costs WHERE provider_account_id = $2), $3, $4, $5, $6, $7)`,
			vid, aid, eff, raw, nullStr(note), nullUUID(adminID), now); err != nil {
			return err
		}
		if out, err = scanCost(tx.QueryRow(ctx, `SELECT `+costCols+` FROM provider_costs WHERE id = $1`, vid)); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "provider_cost.create", EntityType: "provider_account", EntityID: accountID, After: out})
	})
	return out, err
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullUUID(s string) any {
	if s == "" {
		return nil
	}
	u, err := uuid.Parse(s)
	if err != nil {
		return nil
	}
	return u
}

// silence unused imports in builds without these helpers.
var (
	_ = fmt.Sprintf
	_ = smsparts.GSM7
	_ = lines.ClassOTP
)
