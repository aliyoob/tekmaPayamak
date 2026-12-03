package kyc

import (
	"errors"
	"slices"
	"testing"
	"time"

	"tekmapayamak/internal/platform/jalali"
	"tekmapayamak/internal/tenant"
)

func TestValidNationalCode(t *testing.T) {
	tests := []struct {
		in   string
		want bool
	}{
		{"0012345679", true},
		{"1234567891", true},
		{"0045678901", true},
		{"0065432101", true},
		{"0012345678", false}, // wrong check digit
		{"1111111111", false}, // repeated digits
		{"0000000000", false},
		{"001234567", false}, // 9 digits
		{"00123456790", false},
		{"00123a5679", false},
		{"", false},
	}
	for _, tc := range tests {
		if got := ValidNationalCode(tc.in); got != tc.want {
			t.Errorf("ValidNationalCode(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
	if got := NormalizeDigits(" ۰۰۱-۲۳۴۵۶۷-۹ "); got != "0012345679" || !ValidNationalCode(got) {
		t.Errorf("NormalizeDigits Persian = %q", got)
	}
}

func TestValidCompanyID(t *testing.T) {
	tests := []struct {
		in   string
		want bool
	}{
		{"10100000141", true},
		{"10100000160", true},
		{"10100000137", true},
		{"10100000249", true},
		{"10100000142", false}, // wrong check digit
		{"10100000000", false}, // digits 4-9 zero
		{"1010000014", false},
		{"1010000014x", false},
	}
	for _, tc := range tests {
		if got := ValidCompanyID(tc.in); got != tc.want {
			t.Errorf("ValidCompanyID(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestMaskNationalCode(t *testing.T) {
	if got := MaskNationalCode("0012345679"); got != "00******79" {
		t.Errorf("mask = %q", got)
	}
	if got := MaskNationalCode("123"); got != "***" {
		t.Errorf("short mask = %q", got)
	}
}

func TestBirthDateAndAge(t *testing.T) {
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC) // 1405/09/11
	tests := []struct {
		in     string
		ok     bool
		age    int
		adult  bool
		reason string
	}{
		{"1370/05/20", true, 35, true, "adult"},
		{"۱۳۷۰/۰۵/۲۰", true, 35, true, "persian digits"},
		{"1387/09/11", true, 18, true, "18th birthday today"},
		{"1387/09/12", true, 17, false, "18 tomorrow"},
		{"1390/01/01", true, 15, false, "minor"},
		{"1405/09/12", false, 0, false, "future"},
		{"1370/13/01", false, 0, false, "bad month"},
		{"1371/12/30", false, 0, false, "not a leap year"},
		{"1370-05-20", false, 0, false, "dashes"},
		{"1299/01/01", false, 0, false, "out of window"},
	}
	for _, tc := range tests {
		d, ok := ParseBirthDate(tc.in, now)
		if ok != tc.ok {
			t.Errorf("%s: ParseBirthDate(%q) ok = %v", tc.reason, tc.in, ok)
			continue
		}
		if !ok {
			continue
		}
		if got := AgeOn(d, now); got != tc.age {
			t.Errorf("%s: AgeOn = %d, want %d", tc.reason, got, tc.age)
		}
		if (AgeOn(d, now) >= MinimumAge) != tc.adult {
			t.Errorf("%s: adult mismatch", tc.reason)
		}
	}
}

func TestOutcomeOf(t *testing.T) {
	tests := []struct {
		e              *Error
		retry, review  bool
		reason         Reason
		classification string
	}{
		{&Error{Class: ClassTemporary}, true, false, ReasonProviderUnavailable, "timeout"},
		{&Error{Class: ClassReview, Reason: ReasonNameMismatch}, false, true, ReasonNameMismatch, "review"},
		{&Error{Class: ClassReview}, false, true, ReasonOther, "review without reason"},
		{&Error{Class: ClassPermanent, Reason: ReasonDeceased}, false, false, ReasonDeceased, "deceased rejects"},
		{&Error{Class: ClassPermanent, Reason: ReasonInvalidNationalCode}, false, false, ReasonInvalidNationalCode, "not found rejects"},
		{&Error{Class: ClassPermanent, Reason: ReasonShahkarMismatch}, false, true, ReasonShahkarMismatch, "shahkar → manual"},
		{&Error{Class: ClassPermanent, Reason: "bogus"}, false, true, ReasonOther, "unknown reason → manual"},
	}
	for _, tc := range tests {
		retry, review, r := outcomeOf(tc.e)
		if retry != tc.retry || review != tc.review || r != tc.reason {
			t.Errorf("%s: outcomeOf = %v %v %s", tc.classification, retry, review, r)
		}
	}
	if e := AsError(errors.New("dial tcp: timeout")); e.Class != ClassTemporary || e.Reason != ReasonProviderUnavailable {
		t.Errorf("AsError(plain) = %+v", e)
	}
	wrapped := AsError(&Error{Class: ClassPermanent, Reason: ReasonDeceased})
	if wrapped.Class != ClassPermanent {
		t.Errorf("AsError(*Error) = %+v", wrapped)
	}
}

func TestReasonsHaveTexts(t *testing.T) {
	for _, r := range AllReasons() {
		if !r.Valid() || r.Text() == "" {
			t.Errorf("reason %s has no text", r)
		}
	}
	if Reason("nope").Valid() {
		t.Error("unknown reason valid")
	}
}

func TestSniff(t *testing.T) {
	jpeg := []byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00rest")
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	pdf := []byte("%PDF-1.7\n%âãÏÓ\n1 0 obj")
	webm := []byte("\x1a\x45\xdf\xa3\x9f\x42\x86\x81\x01webm")
	mp4 := []byte("\x00\x00\x00\x20ftypisom\x00\x00\x02\x00isomiso2")
	tests := []struct {
		name    string
		content []byte
		allowed map[string]bool
		want    string
		err     error
	}{
		{"jpeg doc", jpeg, documentTypes, "image/jpeg", nil},
		{"png doc", png, documentTypes, "image/png", nil},
		{"pdf doc", pdf, documentTypes, "application/pdf", nil},
		{"html refused", []byte("<html><script>"), documentTypes, "", ErrUnsupportedFile},
		{"empty", nil, documentTypes, "", ErrUnsupportedFile},
		{"webm not a doc", webm, documentTypes, "", ErrUnsupportedFile},
		{"webm liveness", webm, livenessTypes, "video/webm", nil},
		{"mp4 liveness", mp4, livenessTypes, "video/mp4", nil},
		{"pdf not liveness", pdf, livenessTypes, "", ErrUnsupportedFile},
		{"too large", make([]byte, MaxFileSize+1), documentTypes, "", ErrFileTooLarge},
	}
	for _, tc := range tests {
		got, err := sniff(tc.content, tc.allowed)
		if !errors.Is(err, tc.err) || got != tc.want {
			t.Errorf("%s: sniff = %q, %v; want %q, %v", tc.name, got, err, tc.want, tc.err)
		}
	}
}

func TestCleanFileName(t *testing.T) {
	tests := map[string]string{
		"card.jpg":              "card.jpg",
		`C:\Users\me\card.jpg`:  "card.jpg",
		"../../etc/passwd":      "passwd",
		"a\"b\x00c.pdf":         "abc.pdf",
		"":                      "file",
		"/":                     "file",
		"کارت ملی.png":          "کارت ملی.png",
		string(make([]byte, 0)): "file",
	}
	for in, want := range tests {
		if got := CleanFileName(in); got != want {
			t.Errorf("CleanFileName(%q) = %q, want %q", in, got, want)
		}
	}
}

func stepMap(steps []Step) map[StepKey]Step {
	m := map[StepKey]Step{}
	for _, s := range steps {
		if _, dup := m[s.Key]; !dup {
			m[s.Key] = s
		}
	}
	return m
}

func keys(steps []Step) []StepKey {
	var out []StepKey
	for _, s := range steps {
		out = append(out, s.Key)
	}
	return out
}

func currentCount(steps []Step) int {
	n := 0
	for _, s := range steps {
		if s.Status == StepCurrent {
			n++
		}
	}
	return n
}

func TestComputeSteps(t *testing.T) {
	yes, no := true, false
	docs := func(types ...string) []Document {
		var out []Document
		for _, ty := range types {
			out = append(out, Document{Type: ty, Status: tenant.DocumentPending})
		}
		return out
	}
	tests := []struct {
		name    string
		in      stepInput
		keys    []StepKey
		current StepKey // "" = none
		check   map[StepKey]StepStatus
		reason  map[StepKey]Reason
	}{
		{
			name:    "individual new",
			in:      stepInput{accountType: tenant.TypeIndividual, livenessAvailable: true},
			keys:    []StepKey{StepMobile, StepIdentity, StepLiveness, StepCommitment},
			current: StepIdentity,
			check:   map[StepKey]StepStatus{StepMobile: StepDone, StepLiveness: StepTodo, StepCommitment: StepTodo},
		},
		{
			name:    "individual checking",
			in:      stepInput{accountType: tenant.TypeIndividual, person: subjectChecking, livenessAvailable: true},
			keys:    []StepKey{StepMobile, StepIdentity, StepLiveness, StepCommitment},
			current: "",
			check:   map[StepKey]StepStatus{StepIdentity: StepWaiting},
		},
		{
			name:    "individual rejected",
			in:      stepInput{accountType: tenant.TypeIndividual, person: subjectRejected, personReason: ReasonDeceased, livenessAvailable: true},
			keys:    []StepKey{StepMobile, StepIdentity, StepLiveness, StepCommitment},
			current: "",
			check:   map[StepKey]StepStatus{StepIdentity: StepFailed},
			reason:  map[StepKey]Reason{StepIdentity: ReasonDeceased},
		},
		{
			name: "shahkar mismatch takes the manual level-1 path",
			in: stepInput{accountType: tenant.TypeIndividual, person: subjectPending, personReason: ReasonShahkarMismatch,
				docs: docs(DocNationalCard), livenessAvailable: true},
			keys:    []StepKey{StepMobile, StepIdentity, StepDocuments, StepReview, StepLiveness, StepCommitment},
			current: StepDocuments,
			check:   map[StepKey]StepStatus{StepIdentity: StepFailed, StepReview: StepTodo},
			reason:  map[StepKey]Reason{StepIdentity: ReasonShahkarMismatch},
		},
		{
			name: "manual level 1 with documents is ready for review",
			in: stepInput{accountType: tenant.TypeIndividual, person: subjectPending, personReason: ReasonShahkarMismatch,
				docs: docs(DocNationalCard, DocSelfie), livenessAvailable: true},
			keys:    []StepKey{StepMobile, StepIdentity, StepDocuments, StepReview, StepLiveness, StepCommitment},
			current: StepReview,
			check:   map[StepKey]StepStatus{StepDocuments: StepDone},
		},
		{
			name: "manual level 1 in review",
			in: stepInput{accountType: tenant.TypeIndividual, person: subjectPending, reviewRequested: true, reviewLevel: 1,
				docs: docs(DocNationalCard, DocSelfie), livenessAvailable: true},
			keys:    []StepKey{StepMobile, StepIdentity, StepDocuments, StepReview, StepLiveness, StepCommitment},
			current: "",
			check:   map[StepKey]StepStatus{StepIdentity: StepWaiting, StepReview: StepWaiting},
		},
		{
			name:    "level 1 automatic path",
			in:      stepInput{accountType: tenant.TypeIndividual, level: 1, person: subjectVerified, livenessAvailable: true},
			keys:    []StepKey{StepMobile, StepIdentity, StepLiveness, StepCommitment},
			current: StepLiveness,
			check:   map[StepKey]StepStatus{StepIdentity: StepDone, StepCommitment: StepTodo},
		},
		{
			name: "liveness passed, commitment current",
			in: stepInput{accountType: tenant.TypeIndividual, level: 1, person: subjectVerified, livenessAvailable: true,
				livenessPassed: true},
			keys:    []StepKey{StepMobile, StepIdentity, StepLiveness, StepCommitment},
			current: StepCommitment,
			check:   map[StepKey]StepStatus{StepLiveness: StepDone},
		},
		{
			name: "liveness failed → documents and review",
			in: stepInput{accountType: tenant.TypeIndividual, level: 1, person: subjectVerified, livenessAvailable: true,
				livenessFailed: true},
			keys:    []StepKey{StepMobile, StepIdentity, StepDocuments, StepLiveness, StepCommitment, StepReview},
			current: StepDocuments,
			check:   map[StepKey]StepStatus{StepLiveness: StepFailed, StepReview: StepTodo},
			reason:  map[StepKey]Reason{StepLiveness: ReasonLivenessFailed},
		},
		{
			name: "rejected document fails the step",
			in: stepInput{accountType: tenant.TypeIndividual, level: 1, person: subjectVerified, livenessAvailable: false,
				docs: []Document{{Type: DocNationalCard, Status: tenant.DocumentRejected, Reason: ReasonDocumentUnreadable},
					{Type: DocSelfie, Status: tenant.DocumentPending}}},
			keys:    []StepKey{StepMobile, StepIdentity, StepDocuments, StepCommitment, StepReview},
			current: "",
			check:   map[StepKey]StepStatus{StepDocuments: StepFailed},
			reason:  map[StepKey]Reason{StepDocuments: ReasonDocumentUnreadable},
		},
		{
			name: "no liveness provider: documents, commitment then review",
			in: stepInput{accountType: tenant.TypeIndividual, level: 1, person: subjectVerified, commitmentSigned: true,
				docs: docs(DocNationalCard, DocSelfie)},
			keys:    []StepKey{StepMobile, StepIdentity, StepDocuments, StepCommitment, StepReview},
			current: StepReview,
			check:   map[StepKey]StepStatus{StepDocuments: StepDone, StepCommitment: StepDone},
		},
		{
			name:    "no liveness provider: the level-2 path is manual from the start",
			in:      stepInput{accountType: tenant.TypeIndividual},
			keys:    []StepKey{StepMobile, StepIdentity, StepDocuments, StepCommitment, StepReview},
			current: StepIdentity,
		},
		{
			name:    "level 2 done",
			in:      stepInput{accountType: tenant.TypeIndividual, level: 2, kycStatus: tenant.KYCVerified},
			keys:    []StepKey{StepMobile, StepIdentity, StepLiveness, StepCommitment},
			current: "",
			check:   map[StepKey]StepStatus{StepIdentity: StepDone, StepLiveness: StepDone, StepCommitment: StepDone},
		},
		{
			name:    "company new",
			in:      stepInput{accountType: tenant.TypeCompany, livenessAvailable: true},
			keys:    []StepKey{StepMobile, StepIdentity, StepCompany, StepLiveness, StepCommitment},
			current: StepIdentity,
			check:   map[StepKey]StepStatus{StepCompany: StepTodo},
		},
		{
			name:    "company level 1: company current",
			in:      stepInput{accountType: tenant.TypeCompany, level: 1, person: subjectVerified, livenessAvailable: true},
			keys:    []StepKey{StepMobile, StepIdentity, StepCompany, StepLiveness, StepCommitment},
			current: StepCompany,
		},
		{
			name: "company dissolved",
			in: stepInput{accountType: tenant.TypeCompany, level: 1, person: subjectVerified, livenessAvailable: true,
				company: subjectRejected, companyReason: ReasonCompanyInactive},
			keys:    []StepKey{StepMobile, StepIdentity, StepCompany, StepLiveness, StepCommitment},
			current: "",
			check:   map[StepKey]StepStatus{StepCompany: StepFailed},
			reason:  map[StepKey]Reason{StepCompany: ReasonCompanyInactive},
		},
		{
			name: "company signatory: automatic path",
			in: stepInput{accountType: tenant.TypeCompany, level: 1, person: subjectVerified, livenessAvailable: true,
				company: subjectVerified, signatoryMatch: &yes},
			keys:    []StepKey{StepMobile, StepIdentity, StepCompany, StepLiveness, StepCommitment},
			current: StepLiveness,
			check:   map[StepKey]StepStatus{StepCompany: StepDone},
		},
		{
			name: "company not signatory: gazette and letter",
			in: stepInput{accountType: tenant.TypeCompany, level: 1, person: subjectVerified, livenessAvailable: true,
				livenessPassed: true, company: subjectVerified, signatoryMatch: &no},
			keys:    []StepKey{StepMobile, StepIdentity, StepCompany, StepDocuments, StepLiveness, StepCommitment, StepReview},
			current: StepDocuments,
			check:   map[StepKey]StepStatus{StepLiveness: StepDone},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			steps := computeSteps(tc.in)
			if got := keys(steps); !slices.Equal(got, tc.keys) {
				t.Fatalf("keys = %v, want %v", got, tc.keys)
			}
			if n := currentCount(steps); n > 1 {
				t.Fatalf("%d current steps: %+v", n, steps)
			}
			m := stepMap(steps)
			if tc.current != "" && m[tc.current].Status != StepCurrent {
				t.Errorf("current = %+v, want %s current (%+v)", m[tc.current], tc.current, steps)
			}
			if tc.current == "" && currentCount(steps) != 0 {
				t.Errorf("unexpected current step: %+v", steps)
			}
			for k, want := range tc.check {
				if m[k].Status != want {
					t.Errorf("%s = %s, want %s", k, m[k].Status, want)
				}
			}
			for k, want := range tc.reason {
				if m[k].Reason != want {
					t.Errorf("%s reason = %s, want %s", k, m[k].Reason, want)
				}
			}
			for _, s := range steps {
				wantLevel := 2
				switch s.Key {
				case StepMobile:
					wantLevel = 0
				case StepIdentity:
					wantLevel = 1
				}
				if (s.Key == StepMobile || s.Key == StepIdentity) && s.Level != wantLevel {
					t.Errorf("%s level = %d", s.Key, s.Level)
				}
			}
		})
	}
}

func TestStepsMissing(t *testing.T) {
	no := false
	tests := []struct {
		name  string
		in    stepInput
		level int
		want  []string
	}{
		{"level 1 nothing", stepInput{accountType: tenant.TypeIndividual}, 1,
			[]string{"identity", "documents.national_card", "documents.selfie"}},
		{"level 1 complete", stepInput{accountType: tenant.TypeIndividual, person: subjectPending,
			docs: []Document{{Type: DocNationalCard}, {Type: DocSelfie}}}, 1, nil},
		{"level 2 individual", stepInput{accountType: tenant.TypeIndividual, level: 1, person: subjectVerified}, 2,
			[]string{"commitment", "documents.national_card", "documents.selfie"}},
		{"level 2 liveness passed", stepInput{accountType: tenant.TypeIndividual, level: 1, livenessPassed: true, commitmentSigned: true}, 2, nil},
		{"level 2 company not signatory", stepInput{accountType: tenant.TypeCompany, level: 1, livenessPassed: true,
			commitmentSigned: true, company: subjectVerified, signatoryMatch: &no}, 2,
			[]string{"documents.official_gazette", "documents.letterhead_introduction"}},
		{"level 2 company missing", stepInput{accountType: tenant.TypeCompany, level: 1, livenessPassed: true, commitmentSigned: true}, 2,
			[]string{"company", "documents.official_gazette", "documents.letterhead_introduction"}},
	}
	for _, tc := range tests {
		if got := stepsMissing(tc.in, tc.level); !slices.Equal(got, tc.want) {
			t.Errorf("%s: missing = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestAddressString(t *testing.T) {
	a := Address{Province: "تهران", City: "تهران", Line: "خیابان ولیعصر"}
	if got := a.String(); got != "تهران، خیابان ولیعصر" {
		t.Errorf("String = %q", got)
	}
	_ = jalali.Date{}
}
