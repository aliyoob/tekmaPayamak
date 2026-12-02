package kyc

// Reason is why a check or a review failed (KycReasonCode in the portal
// spec). The panel shows a fixed Persian text and the way to fix it; the
// API only carries the code.
type Reason string

const (
	ReasonInvalidNationalCode Reason = "invalid_national_code"
	ReasonIdentityMismatch    Reason = "identity_mismatch"
	ReasonDeceased            Reason = "deceased"
	ReasonUnderAge            Reason = "under_age"
	ReasonShahkarMismatch     Reason = "shahkar_mismatch"
	ReasonPostalInvalid       Reason = "postal_invalid"
	ReasonCompanyNotFound     Reason = "company_not_found"
	ReasonCompanyInactive     Reason = "company_inactive"
	ReasonNotSignatory        Reason = "not_signatory"
	ReasonDocumentUnreadable  Reason = "document_unreadable"
	ReasonDocumentMissing     Reason = "document_missing"
	ReasonNameMismatch        Reason = "name_mismatch"
	ReasonLivenessFailed      Reason = "liveness_failed"
	ReasonProviderUnavailable Reason = "provider_unavailable"
	ReasonOther               Reason = "other"
)

// reasonTexts are the Persian texts of the reasons (notifications; the
// panel has its own copy with the fix).
var reasonTexts = map[Reason]string{
	ReasonInvalidNationalCode: "کد ملی واردشده در ثبت احوال پیدا نشد.",
	ReasonIdentityMismatch:    "کد ملی و تاریخ تولد با اطلاعات ثبت احوال مطابقت ندارد.",
	ReasonDeceased:            "این کد ملی در ثبت احوال به نام فرد فوت‌شده ثبت شده است.",
	ReasonUnderAge:            "برای احراز هویت باید دست‌کم ۱۸ سال داشته باشید.",
	ReasonShahkarMismatch:     "این شماره موبایل به نام کد ملی شما ثبت نشده است.",
	ReasonPostalInvalid:       "کد پستی معتبر نیست.",
	ReasonCompanyNotFound:     "شناسه ملی شرکت در سامانه اشخاص حقوقی پیدا نشد.",
	ReasonCompanyInactive:     "شرکت در سامانه اشخاص حقوقی فعال نیست (منحل یا در حال تصفیه).",
	ReasonNotSignatory:        "نماینده جزو صاحبان امضای مجاز شرکت نیست.",
	ReasonDocumentUnreadable:  "مدرک بارگذاری‌شده خوانا نیست.",
	ReasonDocumentMissing:     "مدارک لازم کامل نیست.",
	ReasonNameMismatch:        "نام در مدارک با نام ثبت‌شده مطابقت ندارد.",
	ReasonLivenessFailed:      "زنده‌سنجی موفق نبود.",
	ReasonProviderUnavailable: "سامانه استعلام در دسترس نبود؛ پرونده شما برای بررسی کارشناس ارسال شد.",
	ReasonOther:               "پرونده شما نیاز به اصلاح دارد.",
}

// Valid reports whether r is a defined reason.
func (r Reason) Valid() bool {
	_, ok := reasonTexts[r]
	return ok
}

// Text is the Persian text of r ("" for an unknown reason).
func (r Reason) Text() string { return reasonTexts[r] }

// AllReasons lists every reason in spec order.
func AllReasons() []Reason {
	return []Reason{ReasonInvalidNationalCode, ReasonIdentityMismatch, ReasonDeceased, ReasonUnderAge, ReasonShahkarMismatch,
		ReasonPostalInvalid, ReasonCompanyNotFound, ReasonCompanyInactive, ReasonNotSignatory, ReasonDocumentUnreadable,
		ReasonDocumentMissing, ReasonNameMismatch, ReasonLivenessFailed, ReasonProviderUnavailable, ReasonOther}
}

// outcomeOf maps an inquiry error to what happens to the case: a
// temporary error is retried (never a rejection); a review error or a
// Shahkar/name mismatch goes to manual review (pending); other permanent
// errors reject with their reason.
func outcomeOf(e *Error) (retry bool, toReview bool, reason Reason) {
	switch e.Class {
	case ClassTemporary:
		return true, false, ReasonProviderUnavailable
	case ClassReview:
		r := e.Reason
		if r == "" {
			r = ReasonOther
		}
		return false, true, r
	}
	r := e.Reason
	if r == "" || !r.Valid() {
		r = ReasonOther
	}
	switch r {
	case ReasonShahkarMismatch, ReasonNameMismatch, ReasonNotSignatory, ReasonProviderUnavailable, ReasonOther:
		return false, true, r
	}
	return false, false, r
}
