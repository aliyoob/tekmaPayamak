package kyc

import (
	"slices"
	"time"

	"tekmapayamak/internal/tenant"
)

// StepKey names a step of the KYC path (KycStepKey).
type StepKey string

const (
	StepMobile     StepKey = "mobile"
	StepIdentity   StepKey = "identity"
	StepCompany    StepKey = "company"
	StepDocuments  StepKey = "documents"
	StepLiveness   StepKey = "liveness"
	StepCommitment StepKey = "commitment"
	StepReview     StepKey = "review"
)

// StepStatus of a step (KycStepStatus).
type StepStatus string

const (
	StepDone    StepStatus = "done"
	StepCurrent StepStatus = "current" // the one step the customer should do now
	StepTodo    StepStatus = "todo"
	StepFailed  StepStatus = "failed"  // the last try failed (Reason); do it again
	StepWaiting StepStatus = "waiting" // our side: checks running or an admin reviewing
)

// Step is one step of the path.
type Step struct {
	Key    StepKey
	Level  int
	Status StepStatus
	Reason Reason
}

// Document types the customer may upload (KycDocumentType).
const (
	DocNationalCard           = "national_card"
	DocSelfie                 = "selfie"
	DocOfficialGazette        = "official_gazette"
	DocLetterheadIntroduction = "letterhead_introduction"
	DocBusinessLicense        = "business_license"
	DocEnamad                 = "enamad"
	DocOther                  = "other"
)

// UploadableDocumentTypes are the types of uploadKycDocument.
var UploadableDocumentTypes = []string{DocNationalCard, DocSelfie, DocOfficialGazette, DocLetterheadIntroduction,
	DocBusinessLicense, DocEnamad, DocOther}

// Document is a KYC document's metadata (KycDocument).
type Document struct {
	ID          string
	Type        string
	FileName    string
	ContentType string
	Size        int64
	Status      string // pending | accepted | rejected
	Reason      Reason
	CreatedAt   time.Time
}

// PersonView is the checked person, without the full national code.
type PersonView struct {
	FullName           string // "" until the registry answered
	NationalCodeMasked string
	BirthDate          string // Jalali YYYY/MM/DD
}

// CompanyView is the registered company.
type CompanyView struct {
	NationalID         string
	Name               string
	RegistrationNumber string
	Status             CompanyStatus // "" until checked
	EconomicCode       string
	SignatoryMatch     *bool
}

// State is what the portal shows on its KYC page (KycState).
type State struct {
	Level            int
	Status           tenant.KYCStatus
	AccountType      tenant.Type
	Steps            []Step
	Person           *PersonView
	Company          *CompanyView
	Address          *Address
	Rejection        Reason
	AttemptsLeft     int
	CommitmentSigned bool
	LivenessPassed   bool
	Documents        []Document
}

// subject statuses (kyc_subjects.status).
const (
	subjectChecking   = "checking"
	subjectVerified   = "verified"
	subjectPending    = "pending" // manual review needed
	subjectRejected   = "rejected"
	subjectSuperseded = "superseded"
)

// stepInput is what the path depends on (pure, unit-tested).
type stepInput struct {
	accountType tenant.Type
	kycStatus   tenant.KYCStatus
	level       int
	// person / company subject status ("" = none) and reason.
	person, company             string
	personReason, companyReason Reason
	signatoryMatch              *bool
	livenessPassed              bool
	livenessFailed              bool // last session failed
	livenessAvailable           bool // the provider can run liveness
	commitmentSigned            bool
	reviewRequested             bool
	reviewLevel                 int
	docs                        []Document
}

// docState is the state of the required documents of types: done when
// each has a pending or accepted copy (and none of them only rejected);
// failed with the rejection reason when a type has only rejected copies.
func docState(docs []Document, types ...string) (done bool, failed Reason) {
	done = true
	for _, t := range types {
		var ok bool
		var rej Reason
		for _, d := range docs {
			if d.Type != t {
				continue
			}
			if d.Status == tenant.DocumentRejected {
				if rej == "" {
					rej = d.Reason
					if rej == "" {
						rej = ReasonDocumentUnreadable
					}
				}
				continue
			}
			ok = true
		}
		if !ok {
			done = false
			if rej != "" && failed == "" {
				failed = rej
			}
		}
	}
	return done, failed
}

// requiredDocs returns the document types a manual case needs at level
// (identity documents unless liveness passed; the company's gazette and
// introduction letter when the representative is not a known signatory).
func requiredDocs(in stepInput, level int) []string {
	var out []string
	if level == 1 || !in.livenessPassed {
		out = append(out, DocNationalCard, DocSelfie)
	}
	if level == 2 && in.accountType == tenant.TypeCompany && (in.signatoryMatch == nil || !*in.signatoryMatch) {
		out = append(out, DocOfficialGazette, DocLetterheadIntroduction)
	}
	return out
}

// manualLevel2 reports whether level 2 goes through documents and an
// admin review instead of the automatic liveness path.
func manualLevel2(in stepInput) bool {
	switch {
	case in.reviewRequested && in.reviewLevel == 2:
		return true
	case in.livenessFailed && !in.livenessPassed, !in.livenessAvailable && !in.livenessPassed:
		return true
	case in.accountType == tenant.TypeCompany && in.company == subjectVerified && (in.signatoryMatch == nil || !*in.signatoryMatch):
		return true
	case in.accountType == tenant.TypeCompany && in.company == subjectPending:
		return true
	}
	return false
}

// computeSteps returns the ordered path (level 1 then level 2) with each
// step's status. At most one step is StepCurrent: the first one that is
// open and whose prerequisites are met.
func computeSteps(in stepInput) []Step {
	var cs []stepCand
	add := func(k StepKey, level int, st StepStatus, r Reason, open, ready bool) {
		cs = append(cs, stepCand{Step: Step{Key: k, Level: level, Status: st, Reason: r}, open: open, ready: ready})
	}
	add(StepMobile, 0, StepDone, "", false, false)

	// ---- level 1
	manual1 := in.level < 1 && (in.person == subjectPending || (in.reviewRequested && in.reviewLevel == 1))
	switch {
	case in.level >= 1:
		add(StepIdentity, 1, StepDone, "", false, false)
	case in.person == subjectChecking:
		add(StepIdentity, 1, StepWaiting, "", false, false)
	case in.person == subjectRejected:
		add(StepIdentity, 1, StepFailed, in.personReason, true, true)
	case in.person == subjectPending && in.personReason != "":
		add(StepIdentity, 1, StepFailed, in.personReason, false, false)
	case in.person == subjectPending:
		add(StepIdentity, 1, StepWaiting, "", false, false)
	default:
		add(StepIdentity, 1, StepTodo, "", true, true)
	}
	if manual1 {
		docsDone, docsFailed := docState(in.docs, requiredDocs(in, 1)...)
		switch {
		case docsDone:
			add(StepDocuments, 1, StepDone, "", false, false)
		case docsFailed != "":
			add(StepDocuments, 1, StepFailed, docsFailed, true, true)
		default:
			add(StepDocuments, 1, StepTodo, "", true, true)
		}
		switch {
		case in.reviewRequested:
			add(StepReview, 1, StepWaiting, "", false, false)
		default:
			add(StepReview, 1, StepTodo, "", true, docsDone)
		}
	}

	// ---- level 2
	l1 := in.level >= 1
	if in.level >= 2 {
		if in.accountType == tenant.TypeCompany {
			add(StepCompany, 2, StepDone, "", false, false)
		}
		add(StepLiveness, 2, StepDone, "", false, false)
		add(StepCommitment, 2, StepDone, "", false, false)
		return finishSteps(cs)
	}
	companyOK := true
	if in.accountType == tenant.TypeCompany {
		switch in.company {
		case subjectVerified:
			add(StepCompany, 2, StepDone, "", false, false)
		case subjectChecking:
			companyOK = false
			add(StepCompany, 2, StepWaiting, "", false, false)
		case subjectPending:
			add(StepCompany, 2, StepWaiting, "", false, false)
		case subjectRejected:
			companyOK = false
			add(StepCompany, 2, StepFailed, in.companyReason, true, l1)
		default:
			companyOK = false
			add(StepCompany, 2, StepTodo, "", true, l1)
		}
	}
	manual := manualLevel2(in)
	var docsDone bool
	if manual {
		var docsFailed Reason
		docsDone, docsFailed = docState(in.docs, requiredDocs(in, 2)...)
		switch {
		case docsDone && len(requiredDocs(in, 2)) > 0:
			add(StepDocuments, 2, StepDone, "", false, false)
		case docsDone:
		case docsFailed != "":
			add(StepDocuments, 2, StepFailed, docsFailed, true, l1)
		default:
			add(StepDocuments, 2, StepTodo, "", true, l1)
		}
	}
	switch {
	case in.livenessPassed:
		add(StepLiveness, 2, StepDone, "", false, false)
	case manual:
		// The manual path replaces liveness (documents + review); a failed
		// session stays visible with its reason.
		if in.livenessFailed {
			add(StepLiveness, 2, StepFailed, ReasonLivenessFailed, false, false)
		}
	default:
		add(StepLiveness, 2, StepTodo, "", true, l1)
	}
	if in.commitmentSigned {
		add(StepCommitment, 2, StepDone, "", false, false)
	} else {
		add(StepCommitment, 2, StepTodo, "", true, l1)
	}
	if manual {
		switch {
		case in.reviewRequested && in.reviewLevel == 2:
			add(StepReview, 2, StepWaiting, "", false, false)
		default:
			add(StepReview, 2, StepTodo, "", true, l1 && docsDone && in.commitmentSigned && companyOK)
		}
	}
	return finishSteps(cs)
}

// stepCand is a step being computed.
type stepCand struct {
	Step
	open  bool // actionable by the customer once ready
	ready bool // prerequisites met
}

// finishSteps marks the first open and ready step current (a failed one
// keeps its status and reason) and returns the steps.
func finishSteps(cs []stepCand) []Step {
	out := make([]Step, len(cs))
	marked := false
	for i, c := range cs {
		if !marked && c.open && c.ready {
			marked = true
			if c.Status == StepTodo {
				c.Status = StepCurrent
			}
		}
		out[i] = c.Step
	}
	return out
}

// stepsMissing lists the step keys (with document types) a review request
// still needs (IncompleteError.Missing).
func stepsMissing(in stepInput, level int) []string {
	var missing []string
	if level == 1 {
		if in.person == "" || in.person == subjectSuperseded {
			missing = append(missing, string(StepIdentity))
		}
	} else {
		if in.accountType == tenant.TypeCompany && (in.company == "" || in.company == subjectRejected || in.company == subjectChecking) {
			missing = append(missing, string(StepCompany))
		}
		if !in.commitmentSigned {
			missing = append(missing, string(StepCommitment))
		}
	}
	for _, t := range requiredDocs(in, level) {
		if done, _ := docState(in.docs, t); !done {
			missing = append(missing, string(StepDocuments)+"."+t)
		}
	}
	return slices.Clip(missing)
}
