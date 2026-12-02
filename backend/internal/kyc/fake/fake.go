// Package fake is a scriptable KYC inquiry simulator for tests and local
// development (KYC_PROVIDER=fake, TEKMA_ENV dev or test only). It
// implements every inquiry of internal/kyc: civil registry, Shahkar, legal
// entities (with a signatory check), postal codes, IBAN ownership and
// liveness (with media submission). Nothing leaves the process.
//
// # Dev defaults (deterministic, the same in every process)
//
// Everything matches unless one of these rules applies:
//
//	civil registry  birth day 14 → deceased (rejected: deceased)
//	                birth day 15 → provider timeout on every call (retried, then manual review: provider_unavailable)
//	                birth day 16 → timeout on the first call per national code only (shows the retry)
//	                birth day 17 → birth date does not match (rejected: identity_mismatch)
//	                birth day 18 → no such national code (rejected: invalid_national_code)
//	Shahkar         birth day 13 → the mobile is not the person's (pending: shahkar_mismatch);
//	                also any mobile ending in 9999
//	postal code     starting with 0 → unknown (rejected: postal_invalid)
//	company id      last digit 0 → dissolved, 9 → liquidating (rejected: company_inactive),
//	                8 → not registered (rejected: company_not_found),
//	                7 → the representative is not a signatory (documents needed)
//	liveness        birth day 19 → fails (manual path); otherwise any uploaded file passes
//	IBAN            always matches
//
// An age under 18 is refused by the service itself (422 under_age) from the
// birth date, before any inquiry. Names and addresses are realistic Persian
// values derived from the input, so the same input always gives the same
// answer.
//
// Tests script outcomes per national code, postal code or company id with
// the Set* methods, inject provider failures with FailNext and count calls
// with Calls. Every method is safe for concurrent use.
package fake

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"time"

	"tekmapayamak/internal/kyc"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/jalali"
	"tekmapayamak/internal/platform/money"
)

// Kind is the adapter name.
const Kind = "fake"

// Simulated prices (rial, Jibit's published prices; plan §14.1).
var prices = map[kyc.CheckKind]money.Rial{
	kyc.CheckCivilRegistry: 45_000,
	kyc.CheckShahkar:       12_000,
	kyc.CheckLegalEntity:   50_000,
	kyc.CheckSignatory:     50_000,
	kyc.CheckPostal:        0,
	kyc.CheckIBAN:          20_000,
	kyc.CheckLiveness:      200_000,
}

type personScript struct {
	person kyc.Person
	err    *kyc.Error
}

type companyScript struct {
	company kyc.Company
	err     *kyc.Error
}

type postalScript struct {
	addr kyc.Address
	err  *kyc.Error
}

type session struct {
	nationalCode string
	birth        jalali.Date
	expiresAt    time.Time
	media        int
}

type failure struct {
	err   *kyc.Error
	times int
}

// Provider is the simulator. The zero value is not usable; use New.
type Provider struct {
	mu    sync.Mutex
	clock clock.Clock

	persons     map[string]personScript
	shahkar     map[string]bool // national code → matched
	postal      map[string]postalScript
	companies   map[string]companyScript
	signatories map[string]bool // company|national code → matched
	liveness    map[string]kyc.LivenessResult
	iban        map[string]bool
	fail        map[kyc.CheckKind]*failure

	births   map[string]jalali.Date // national code → last birth date seen (Shahkar rule)
	firstErr map[string]bool        // national codes that already failed once (day 16)
	sessions map[string]*session
	calls    map[kyc.CheckKind]int
}

// Compile-time checks: the fake implements every inquiry.
var (
	_ kyc.CivilRegistryInquirer  = (*Provider)(nil)
	_ kyc.ShahkarInquirer        = (*Provider)(nil)
	_ kyc.LegalEntityInquirer    = (*Provider)(nil)
	_ kyc.SignatoryInquirer      = (*Provider)(nil)
	_ kyc.PostalInquirer         = (*Provider)(nil)
	_ kyc.BankAccountInquirer    = (*Provider)(nil)
	_ kyc.LivenessVerifier       = (*Provider)(nil)
	_ kyc.LivenessMediaSubmitter = (*Provider)(nil)
	_ kyc.CostReporter           = (*Provider)(nil)
)

// New returns a simulator with the dev defaults.
func New(clk clock.Clock) *Provider {
	if clk == nil {
		clk = clock.System{}
	}
	p := &Provider{clock: clk}
	p.Reset()
	return p
}

// Reset forgets every script, failure, session and call count.
func (p *Provider) Reset() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.persons, p.shahkar, p.postal = map[string]personScript{}, map[string]bool{}, map[string]postalScript{}
	p.companies, p.signatories, p.liveness = map[string]companyScript{}, map[string]bool{}, map[string]kyc.LivenessResult{}
	p.iban, p.fail, p.births, p.firstErr = map[string]bool{}, map[kyc.CheckKind]*failure{}, map[string]jalali.Date{}, map[string]bool{}
	p.sessions, p.calls = map[string]*session{}, map[kyc.CheckKind]int{}
}

// Kind implements kyc.Inquirer.
func (p *Provider) Kind() string { return Kind }

// Cost implements kyc.CostReporter with Jibit's published prices.
func (p *Provider) Cost(kind kyc.CheckKind) money.Rial { return prices[kind] }

// ---------------------------------------------------------------- scripting

// SetPerson scripts the registry answer for a national code.
func (p *Provider) SetPerson(nationalCode string, person kyc.Person) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.persons[nationalCode] = personScript{person: person}
}

// SetPersonError scripts a registry error for a national code.
func (p *Provider) SetPersonError(nationalCode string, err *kyc.Error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.persons[nationalCode] = personScript{err: err}
}

// SetShahkar scripts whether mobiles match a national code.
func (p *Provider) SetShahkar(nationalCode string, matched bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.shahkar[nationalCode] = matched
}

// SetPostal scripts the address of a postal code.
func (p *Provider) SetPostal(postalCode string, addr kyc.Address) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.postal[postalCode] = postalScript{addr: addr}
}

// SetPostalError scripts an error for a postal code.
func (p *Provider) SetPostalError(postalCode string, err *kyc.Error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.postal[postalCode] = postalScript{err: err}
}

// SetCompany scripts the registry record of a company.
func (p *Provider) SetCompany(nationalID string, c kyc.Company) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.companies[nationalID] = companyScript{company: c}
}

// SetCompanyError scripts a registry error for a company.
func (p *Provider) SetCompanyError(nationalID string, err *kyc.Error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.companies[nationalID] = companyScript{err: err}
}

// SetSignatory scripts whether a person signs for a company.
func (p *Provider) SetSignatory(companyID, nationalCode string, matched bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.signatories[companyID+"|"+nationalCode] = matched
}

// SetLiveness scripts the liveness result of a person.
func (p *Provider) SetLiveness(nationalCode string, r kyc.LivenessResult) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.liveness[nationalCode] = r
}

// SetIBAN scripts whether an IBAN belongs to a national code.
func (p *Provider) SetIBAN(iban, nationalCode string, matched bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.iban[iban+"|"+nationalCode] = matched
}

// FailNext makes the next times calls of kind return err (whatever the
// input), before any script or rule.
func (p *Provider) FailNext(kind kyc.CheckKind, err *kyc.Error, times int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.fail[kind] = &failure{err: err, times: times}
}

// Calls returns how many inquiries of kind reached the simulator.
func (p *Provider) Calls(kind kyc.CheckKind) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls[kind]
}

// Timeout is the temporary error the simulator returns for an unavailable
// provider.
func Timeout() *kyc.Error {
	return &kyc.Error{Class: kyc.ClassTemporary, Reason: kyc.ReasonProviderUnavailable, Code: "fake.timeout", Message: "simulated timeout"}
}

// Permanent is a permanent error with reason.
func Permanent(reason kyc.Reason) *kyc.Error {
	return &kyc.Error{Class: kyc.ClassPermanent, Reason: reason, Code: "fake." + string(reason)}
}

// begin counts a call and returns a scripted failure (lock held).
func (p *Provider) begin(kind kyc.CheckKind) *kyc.Error {
	p.calls[kind]++
	if f := p.fail[kind]; f != nil && f.times > 0 {
		f.times--
		return f.err
	}
	return nil
}

// ---------------------------------------------------------------- inquiries

// PersonIdentity implements kyc.CivilRegistryInquirer.
func (p *Provider) PersonIdentity(ctx context.Context, nationalCode string, birthDate jalali.Date) (kyc.Person, error) {
	if err := ctx.Err(); err != nil {
		return kyc.Person{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if e := p.begin(kyc.CheckCivilRegistry); e != nil {
		return kyc.Person{}, e
	}
	p.births[nationalCode] = birthDate
	if s, ok := p.persons[nationalCode]; ok {
		if s.err != nil {
			return kyc.Person{}, s.err
		}
		return s.person, nil
	}
	switch birthDate.Day {
	case 14:
		person := personFor(nationalCode)
		person.Alive = false
		return person, nil
	case 15:
		return kyc.Person{}, Timeout()
	case 16:
		if !p.firstErr[nationalCode] {
			p.firstErr[nationalCode] = true
			return kyc.Person{}, Timeout()
		}
	case 17:
		return kyc.Person{}, Permanent(kyc.ReasonIdentityMismatch)
	case 18:
		return kyc.Person{}, Permanent(kyc.ReasonInvalidNationalCode)
	}
	return personFor(nationalCode), nil
}

// MobileOwnership implements kyc.ShahkarInquirer.
func (p *Provider) MobileOwnership(ctx context.Context, nationalCode, msisdn string) (kyc.Match, error) {
	if err := ctx.Err(); err != nil {
		return kyc.Match{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if e := p.begin(kyc.CheckShahkar); e != nil {
		return kyc.Match{}, e
	}
	if m, ok := p.shahkar[nationalCode]; ok {
		return kyc.Match{Matched: m}, nil
	}
	if b, ok := p.births[nationalCode]; ok && b.Day == 13 {
		return kyc.Match{Matched: false}, nil
	}
	return kyc.Match{Matched: !strings.HasSuffix(msisdn, "9999")}, nil
}

// PostalAddress implements kyc.PostalInquirer.
func (p *Provider) PostalAddress(ctx context.Context, postalCode string) (kyc.Address, error) {
	if err := ctx.Err(); err != nil {
		return kyc.Address{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if e := p.begin(kyc.CheckPostal); e != nil {
		return kyc.Address{}, e
	}
	if s, ok := p.postal[postalCode]; ok {
		if s.err != nil {
			return kyc.Address{}, s.err
		}
		return s.addr, nil
	}
	if strings.HasPrefix(postalCode, "0") {
		return kyc.Address{}, Permanent(kyc.ReasonPostalInvalid)
	}
	return addressFor(postalCode), nil
}

// Company implements kyc.LegalEntityInquirer.
func (p *Provider) Company(ctx context.Context, nationalID string) (kyc.Company, error) {
	if err := ctx.Err(); err != nil {
		return kyc.Company{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if e := p.begin(kyc.CheckLegalEntity); e != nil {
		return kyc.Company{}, e
	}
	if s, ok := p.companies[nationalID]; ok {
		if s.err != nil {
			return kyc.Company{}, s.err
		}
		return s.company, nil
	}
	c := companyFor(nationalID)
	switch nationalID[len(nationalID)-1] {
	case '0':
		c.Status = kyc.CompanyDissolved
	case '9':
		c.Status = kyc.CompanyLiquidating
	case '8':
		return kyc.Company{}, Permanent(kyc.ReasonCompanyNotFound)
	}
	return c, nil
}

// IsSignatory implements kyc.SignatoryInquirer.
func (p *Provider) IsSignatory(ctx context.Context, companyID, nationalCode string) (kyc.Match, error) {
	if err := ctx.Err(); err != nil {
		return kyc.Match{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if e := p.begin(kyc.CheckSignatory); e != nil {
		return kyc.Match{}, e
	}
	if m, ok := p.signatories[companyID+"|"+nationalCode]; ok {
		return kyc.Match{Matched: m}, nil
	}
	if s, ok := p.companies[companyID]; ok && len(s.company.Signatories) > 0 {
		for _, sg := range s.company.Signatories {
			if sg.NationalCode == nationalCode {
				return kyc.Match{Matched: true}, nil
			}
		}
		return kyc.Match{Matched: false}, nil
	}
	return kyc.Match{Matched: !strings.HasSuffix(companyID, "7")}, nil
}

// IBANOwnership implements kyc.BankAccountInquirer.
func (p *Provider) IBANOwnership(ctx context.Context, iban, nationalCode string) (kyc.Match, error) {
	if err := ctx.Err(); err != nil {
		return kyc.Match{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if e := p.begin(kyc.CheckIBAN); e != nil {
		return kyc.Match{}, e
	}
	if m, ok := p.iban[iban+"|"+nationalCode]; ok {
		return kyc.Match{Matched: m}, nil
	}
	return kyc.Match{Matched: true}, nil
}

// StartSession implements kyc.LivenessVerifier: a 10-minute session whose
// phrase is six Persian digits.
func (p *Provider) StartSession(ctx context.Context, nationalCode string, birthDate jalali.Date) (kyc.Session, error) {
	if err := ctx.Err(); err != nil {
		return kyc.Session{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if e := p.begin(kyc.CheckLiveness); e != nil {
		return kyc.Session{}, e
	}
	id := "fake-" + randomDigits(12)
	exp := p.clock.Now().UTC().Add(10 * time.Minute)
	p.sessions[id] = &session{nationalCode: nationalCode, birth: birthDate, expiresAt: exp}
	return kyc.Session{ID: id, Phrase: persianDigits(randomDigits(6)), ExpiresAt: exp}, nil
}

// SubmitMedia implements kyc.LivenessMediaSubmitter.
func (p *Provider) SubmitMedia(ctx context.Context, sessionID, contentType string, media []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	s, ok := p.sessions[sessionID]
	if !ok {
		return Permanent(kyc.ReasonLivenessFailed)
	}
	s.media = len(media)
	return nil
}

// Result implements kyc.LivenessVerifier.
func (p *Provider) Result(ctx context.Context, sessionID string) (kyc.LivenessResult, error) {
	if err := ctx.Err(); err != nil {
		return kyc.LivenessResult{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	s, ok := p.sessions[sessionID]
	if !ok {
		return kyc.LivenessResult{}, Permanent(kyc.ReasonLivenessFailed)
	}
	if r, ok := p.liveness[s.nationalCode]; ok {
		return r, nil
	}
	if s.media == 0 || s.birth.Day == 19 {
		return kyc.LivenessResult{Status: kyc.LivenessFailed, Reason: kyc.ReasonLivenessFailed}, nil
	}
	return kyc.LivenessResult{Status: kyc.LivenessPassed}, nil
}

// ---------------------------------------------------------------- generated data

var (
	firstNames  = []string{"علی", "محمد", "زهرا", "فاطمه", "حسین", "مریم", "رضا", "سارا", "مهدی", "نرگس", "امیر", "الهام"}
	lastNames   = []string{"احمدی", "محمدی", "حسینی", "رضایی", "کریمی", "موسوی", "جعفری", "کاظمی", "صادقی", "رحیمی", "قاسمی", "نوری"}
	fatherNames = []string{"حسن", "عباس", "احمد", "جواد", "مجید", "ناصر"}
	places      = [][2]string{{"تهران", "تهران"}, {"اصفهان", "اصفهان"}, {"خراسان رضوی", "مشهد"}, {"فارس", "شیراز"},
		{"آذربایجان شرقی", "تبریز"}, {"البرز", "کرج"}, {"گیلان", "رشت"}, {"خوزستان", "اهواز"}}
	streets   = []string{"خیابان ولیعصر", "خیابان آزادی", "بلوار کشاورز", "خیابان انقلاب", "بلوار فردوسی", "خیابان امام خمینی"}
	alleys    = []string{"کوچه بهار", "کوچه یاس", "کوچه نسترن", "کوچه لاله", "کوچه شقایق"}
	companies = []string{"نوآوران پیام پارس", "داده‌پردازان آریا", "ارتباط گستر سپهر", "فناوران هوشمند البرز", "پیام‌رسان نوین کاسپین"}
	kinds     = []string{"سهامی خاص", "با مسئولیت محدود", "سهامی عام"}
)

// pick chooses deterministically from n options by the hash of key and a
// salt.
func pick(key, salt string, n int) int {
	sum := sha256.Sum256([]byte(salt + "|" + key))
	return (int(sum[0])<<8 | int(sum[1])) % n
}

func personFor(nationalCode string) kyc.Person {
	return kyc.Person{
		FirstName:  firstNames[pick(nationalCode, "first", len(firstNames))],
		LastName:   lastNames[pick(nationalCode, "last", len(lastNames))],
		FatherName: fatherNames[pick(nationalCode, "father", len(fatherNames))],
		Alive:      true,
	}
}

func addressFor(postalCode string) kyc.Address {
	pl := places[pick(postalCode, "place", len(places))]
	line := fmt.Sprintf("%s، %s، پلاک %s، واحد %s",
		streets[pick(postalCode, "street", len(streets))],
		alleys[pick(postalCode, "alley", len(alleys))],
		persianDigits(fmt.Sprint(1+pick(postalCode, "no", 120)%120)),
		persianDigits(fmt.Sprint(1+pick(postalCode, "unit", 12)%12)))
	return kyc.Address{PostalCode: postalCode, Province: pl[0], City: pl[1], Line: line}
}

func companyFor(nationalID string) kyc.Company {
	addr := addressFor("1" + nationalID[1:10])
	return kyc.Company{
		NationalID:         nationalID,
		Name:               "شرکت " + companies[pick(nationalID, "name", len(companies))] + " (" + kinds[pick(nationalID, "kind", len(kinds))] + ")",
		RegistrationNumber: fmt.Sprint(100000 + pick(nationalID, "reg", 1<<16)%800000),
		RegisteredAt:       time.Date(2015+pick(nationalID, "year", 10)%10, time.March, 21, 0, 0, 0, 0, time.UTC),
		Status:             kyc.CompanyActive,
		EconomicCode:       "4" + nationalID,
		Address:            addr.String(),
		PostalCode:         addr.PostalCode,
	}
}

func randomDigits(n int) string {
	var b strings.Builder
	for range n {
		d, err := rand.Int(rand.Reader, big.NewInt(10))
		if err != nil {
			b.WriteByte('7')
			continue
		}
		b.WriteByte(byte('0' + d.Int64()))
	}
	return b.String()
}

func persianDigits(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return '۰' + (r - '0')
		}
		return r
	}, s)
}
