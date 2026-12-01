package pishgamrayan

import (
	"slices"
	"strconv"

	"tekmapayamak/internal/providers"
)

// StatusCode is the statusCode field PishgamRayan returns in almost every
// response body (web service guide API 2.3, appendix "مرجع کامل کدهای
// وضعیت"; the SmartSMS guide API 2.8 shares the same table). Which value
// means success differs per method (endpoint.success).
type StatusCode int

// Every documented status code. Names follow the guide's enum titles where
// it gives one (general codes) and the Persian description otherwise.
const (
	CodeSuccess                         StatusCode = 0  // موفقیت آمیز (generic success)
	CodeSingleSent                      StatusCode = 1  // ارسال تکی انجام شده است (Send, voice sends)
	CodeP2PSent                         StatusCode = 2  // ارسال نظیر به نظیر انجام شده است
	CodeCountMismatch                   StatusCode = 4  // تعداد گیرندگان با تعداد پیامک همخوانی ندارد
	CodeFilteredWords                   StatusCode = 5  // متن پیامک دارای کلمه فیلتر شده است
	CodeLinkNotAllowed                  StatusCode = 6  // مجاز به ارسال لینک نیستید
	CodeEmptyRecipients                 StatusCode = 7  // لیست گیرندگان خالی است
	CodeOrganizationNotFound            StatusCode = 8  // OrganizationNotFound
	CodeOrganizationIsInactive          StatusCode = 9  // OrganizationIsInactive
	CodeOrganizationIsExpired           StatusCode = 10 // OrganizationIsExpired
	CodeOrganizationOrHierarchyInactive StatusCode = 11 // OrganizationOrHierarchyIsInactive
	CodeOutsideOrganizationWindow       StatusCode = 12 // زمان ارسال خارج از بازه مجاز سازمان
	CodeUserSendInactive                StatusCode = 13 // UserSendInactive
	CodeUserIsExpired                   StatusCode = 14 // UserIsExpired
	CodeUserNotFound                    StatusCode = 15 // UserNotFound
	CodeParentOrganizationIsExpired     StatusCode = 16 // ParentOrganizationIsExpired
	CodeSenderInvalid                   StatusCode = 17 // شماره فرستنده یا عامل ارسال معتبر/فعال نیست یا خط منقضی است
	CodeSenderInactive                  StatusCode = 18 // شماره فرستنده غیرفعال است
	CodeSenderExpired                   StatusCode = 19 // شماره فرستنده منقضی شده است
	CodeSendAgentUnavailable            StatusCode = 20 // سرویس عامل ارسال در دسترس نیست
	CodeSendQueueError                  StatusCode = 21 // خطا در ثبت در صف ارسال
	CodeAllBlacklisted                  StatusCode = 22 // لیست گیرندگان با توجه به لیست سیاه خالی است
	CodeTooManyParts                    StatusCode = 23 // تعداد گیرندگان × بخش‌ها بیشتر از ۱۰۰
	CodeEmptyBody                       StatusCode = 24 // متن پیامک خالی است
	CodeFailed                          StatusCode = 25 // ناموفق
	CodeTooManyRecipients               StatusCode = 26 // تعداد گیرندگان بیشتر از ۱۰۰
	CodeQueueError                      StatusCode = 27 // خطا در ثبت در صف
	CodeParamsMismatch                  StatusCode = 29 // پارامترها با پیام تعریف‌شده همخوانی ندارد
	CodeInvalidParams                   StatusCode = 30 // پارامترهای پیام نامعتبر
	CodeTemplateNotFound                StatusCode = 31 // اطلاعات قالب پیامک احرازهویت یافت نشد
	CodeOTPSent                         StatusCode = 32 // ارسال پیامک احرازهویت انجام شده است
	CodeTokenIsNull                     StatusCode = 33 // TokenIsNull
	CodeTokenNotFound                   StatusCode = 34 // TokenNotFound
	CodeIPIsInvalid                     StatusCode = 35 // IpIsInvalid
	CodeBlacklistRemovalError           StatusCode = 36 // خطا در حذف بلک لیست‌ها
	CodeInvalidDate                     StatusCode = 37 // تاریخ به اشتباه وارد شده است
	CodeExceptionCheckError             StatusCode = 38 // خطا در چک کردن استثناء‌ها
	CodeTokenInfoError                  StatusCode = 39 // خطا در دریافت اطلاعات توکن
	CodeLineNoVoice                     StatusCode = 40 // خط امکان ارسال صوتی را ندارد
	CodeVoiceOTPSent                    StatusCode = 41 // ارسال رمز یکبار مصرف صوتی انجام شد (VoiceOtpSent)
	CodeInvalidOTPCode                  StatusCode = 42 // کد دلخواه باید ۴ تا ۸ رقم باشد
	CodeNumberMissing                   StatusCode = 43 // شماره همراه یا ثابت وارد نشده است
	CodeSenderMissing                   StatusCode = 44 // شماره فرستنده وارد نشده است
	CodeCostDeductionError              StatusCode = 45 // خطا در کسر هزینه
	CodeOutboxError                     StatusCode = 46 // خطا در ثبت در صندوق ارسال و حذف از صف
	CodeTitleMissing                    StatusCode = 47 // عنوان وارد نشده است
	CodeFileMissing                     StatusCode = 48 // فایل وارد نشده است
	CodeInvalidFileFormat               StatusCode = 49 // فرمت فایل معتبر نیست
	CodeVoiceUploaded                   StatusCode = 50 // آپلود فایل صوتی انجام شد
	CodeVoiceNotApproved                StatusCode = 51 // فایل صوتی تایید نشده
	CodeVoiceNotFound                   StatusCode = 52 // شناسه صوتی یافت نشد
	CodeInvalidMaxTry                   StatusCode = 53 // حداکثر تلاش باید بزرگتر از صفر باشد
	CodeVoiceUploadError                StatusCode = 54 // خطا در آپلود فایل صوتی
	CodeSenderOperatorInvalid           StatusCode = 55 // نوع اپراتور ارسال کننده صحیح نمی‌باشد
	CodeOutsideAgentWindow              StatusCode = 56 // زمان ارسال خارج از بازه مجاز عامل ارسال
	CodeAllP2PFiltered                  StatusCode = 57 // در ارسال نظیر به نظیر تمام متون فیلتر شده یا حاوی لینک است
	CodeSmartCampaignNotFound           StatusCode = 58 // کمپین ارسال هوشمند یافت نشد
	CodeSmartClubNotFound               StatusCode = 59 // باشگاه ارسال هوشمند یافت نشد
	CodeSmartClubTooManyNumbers         StatusCode = 60 // حداکثر ۱۰۰ شماره برای افزودن به باشگاه
	CodeValidationError                 StatusCode = 61 // ValidationError (body lists the errors)
	CodeForbidden                       StatusCode = 62 // Forbidden: no access to this method
	CodeSmartRequestNotFound            StatusCode = 63 // درخواست ارسال هوشمند یافت نشد
	CodeSmartRequestInvalidStatus       StatusCode = 64 // وضعیت درخواست ارسال هوشمند معتبر نیست
	CodeInvalidOperator                 StatusCode = 65 // اپراتور انتخابی معتبر نیست
	CodeNotEnoughCredit                 StatusCode = 66 // NotEnoughCredit
	CodeVoiceGroupNotFound              StatusCode = 67 // گروه صدا یافت نشد
	CodeSocialFileInvalid               StatusCode = 69 // فایل شبکه اجتماعی وجود ندارد / تایید نشده / متعلق به سازمان نیست
)

// codeInfo is one row of the classification table.
type codeInfo struct {
	// fa is the guide's description, used as providers.Error.Message. It
	// never contains a phone number.
	fa string
	// success marks codes that mean success for at least one method; they
	// are never classified as errors when the endpoint lists them in
	// Endpoint.Success, and are "unexpected" otherwise.
	success bool
	class   providers.ErrorClass
	scope   providers.ErrorScope
	// status is the final status for permanent errors with a precise
	// meaning (providers.Error.Status); "" lets FinalStatus decide.
	status providers.Status
}

// codes is the classification of docs/execution-plan.md §5.1 (and the
// SmartSMS-only codes 58–65, which the plan predates):
//
//   - permanent, request scope: 4–7, 22–24, 26, 30, 37, 42–44, 47–49, 51–53,
//     55, 57, 58–61, 63–65, 67, 69 (23 and 26 mean our chunker has a bug);
//     final status REJECTED_CONTENT for 5, 6, 57 and REJECTED_BLACKLIST for
//     22, FAILED otherwise;
//   - permanent, template scope: 29 (our own parameter check passed before
//     the call, so the provider-side template disagrees) and 31;
//   - outside the sending window: 12, 56 (defer, not a failure);
//   - account blocked: 8–11, 13–16, 33–35, 39, 66 (account scope), 17–19
//     (sender_line), 40 and 62 (capability) — FinalStatus FAILED_PROVIDER;
//   - transient: 20, 21, 25, 27, 36, 38, 45, 46, 54.
var codes = map[StatusCode]codeInfo{
	CodeSuccess:    {fa: "موفقیت آمیز", success: true},
	CodeSingleSent: {fa: "ارسال تکی انجام شده است", success: true},
	CodeP2PSent:    {fa: "ارسال نظیر به نظیر انجام شده است", success: true},
	CodeOTPSent:    {fa: "ارسال پیامک احرازهویت انجام شده است", success: true},
	CodeVoiceOTPSent: {
		fa: "ارسال رمز یکبار مصرف صوتی انجام شد", success: true,
	},
	CodeVoiceUploaded: {fa: "آپلود فایل صوتی انجام شد", success: true},

	CodeCountMismatch:   permanentRequest("تعداد گیرندگان با تعداد پیامک همخوانی ندارد", ""),
	CodeFilteredWords:   permanentRequest("متن پیامک دارای کلمه(کلمات) فیلتر شده است", providers.StatusRejectedContent),
	CodeLinkNotAllowed:  permanentRequest("مجاز به ارسال لینک در متن پیام نمی‌باشید", providers.StatusRejectedContent),
	CodeEmptyRecipients: permanentRequest("لیست گیرندگان خالی است", ""),

	CodeOrganizationNotFound:            blocked("سازمان یافت نشد یا غیرفعال است یا احراز هویت نشده یا ارسال آن غیرفعال است", providers.ScopeAccount),
	CodeOrganizationIsInactive:          blocked("سازمان غیرفعال است", providers.ScopeAccount),
	CodeOrganizationIsExpired:           blocked("سازمان منقضی شده است", providers.ScopeAccount),
	CodeOrganizationOrHierarchyInactive: blocked("سازمان جاری یا یکی از سازمان‌های پدر غیرفعال است یا احراز هویت نشده یا ارسال آن‌ها غیرفعال است", providers.ScopeAccount),
	CodeOutsideOrganizationWindow:       outsideWindow("زمان ارسال خارج از بازه مجاز سازمان می‌باشد"),
	CodeUserSendInactive:                blocked("ارسال کاربر غیرفعال است", providers.ScopeAccount),
	CodeUserIsExpired:                   blocked("کاربر منقضی شده است", providers.ScopeAccount),
	CodeUserNotFound:                    blocked("اطلاعات کاربر پیدا نشد یا احراز هویت انجام نشده یا ارسال کاربر یا کاربر غیرفعال است", providers.ScopeAccount),
	CodeParentOrganizationIsExpired:     blocked("سازمان والد منقضی شده است", providers.ScopeAccount),
	CodeSenderInvalid:                   blocked("شماره فرستنده یا عامل ارسال معتبر یا فعال نیست، یا ارسال غیرفعال است، یا خط منقضی شده است", providers.ScopeSenderLine),
	CodeSenderInactive:                  blocked("شماره فرستنده غیرفعال است", providers.ScopeSenderLine),
	CodeSenderExpired:                   blocked("شماره فرستنده منقضی شده است", providers.ScopeSenderLine),
	CodeSendAgentUnavailable:            transient("سرویس عامل ارسال در دسترس نمی‌باشد"),
	CodeSendQueueError:                  transient("خطا در ثبت در صف ارسال"),
	CodeAllBlacklisted:                  permanentRequest("لیست گیرندگان با توجه به لیست سیاه خالی است", providers.StatusRejectedBlacklist),
	CodeTooManyParts:                    permanentRequest("تعداد گیرندگان با توجه به بخش‌های پیامک بیشتر از ۱۰۰ است", ""),
	CodeEmptyBody:                       permanentRequest("متن پیامک خالی است", ""),
	CodeFailed:                          transient("ناموفق"),
	CodeTooManyRecipients:               permanentRequest("تعداد گیرندگان بیشتر از ۱۰۰ است", ""),
	CodeQueueError:                      transient("خطا در ثبت در صف"),
	CodeParamsMismatch:                  permanentTemplate("پارامترها با پیام تعریف‌شده همخوانی ندارد"),
	CodeInvalidParams:                   permanentRequest("پارامترهای پیام نامعتبر", ""),
	CodeTemplateNotFound:                permanentTemplate("اطلاعات قالب پیامک احرازهویت یافت نشد"),
	CodeTokenIsNull:                     blocked("توکن وارد نشده است", providers.ScopeAccount),
	CodeTokenNotFound:                   blocked("توکن یافت نشد یا اشتباه وارد شده است یا تایید نشده است", providers.ScopeAccount),
	CodeIPIsInvalid:                     blocked("آی پی نامعتبر است", providers.ScopeAccount),
	CodeBlacklistRemovalError:           transient("خطا در حذف بلک لیست‌ها"),
	CodeInvalidDate:                     permanentRequest("تاریخ به اشتباه وارد شده است", ""),
	CodeExceptionCheckError:             transient("خطا در چک کردن استثناء‌ها"),
	CodeTokenInfoError:                  blocked("خطا در دریافت اطلاعات توکن", providers.ScopeAccount),
	CodeLineNoVoice:                     blocked("خط امکان ارسال صوتی را ندارد", providers.ScopeCapability),
	CodeInvalidOTPCode:                  permanentRequest("کد دلخواه باید حداقل ۴ و حداکثر ۸ رقم باشد", ""),
	CodeNumberMissing:                   permanentRequest("شماره همراه یا ثابت وارد نشده است", ""),
	CodeSenderMissing:                   permanentRequest("شماره فرستنده وارد نشده است", ""),
	CodeCostDeductionError:              transient("خطا در کسر هزینه"),
	CodeOutboxError:                     transient("خطا در ثبت در صندوق ارسال و حذف از صف"),
	CodeTitleMissing:                    permanentRequest("عنوان وارد نشده است", ""),
	CodeFileMissing:                     permanentRequest("فایل وارد نشده است", ""),
	CodeInvalidFileFormat:               permanentRequest("فرمت فایل معتبر نیست", ""),
	CodeVoiceNotApproved:                permanentRequest("فایل صوتی تایید نشده", ""),
	CodeVoiceNotFound:                   permanentRequest("شناسه صوتی یافت نشد", ""),
	CodeInvalidMaxTry:                   permanentRequest("حداکثر تلاش باید بزرگتر از صفر باشد", ""),
	CodeVoiceUploadError:                transient("خطا در آپلود فایل صوتی"),
	CodeSenderOperatorInvalid:           permanentRequest("نوع اپراتور ارسال کننده صحیح نمی‌باشد", ""),
	CodeOutsideAgentWindow:              outsideWindow("زمان ارسال خارج از بازه مجاز عامل ارسال پیامک می‌باشد"),
	CodeAllP2PFiltered:                  permanentRequest("در ارسال نظیر به نظیر تمام متون پیامک دارای کلمه فیلتر شده یا حاوی لینک است", providers.StatusRejectedContent),
	CodeSmartCampaignNotFound:           permanentRequest("کمپین ارسال هوشمند یافت نشد", ""),
	CodeSmartClubNotFound:               permanentRequest("باشگاه ارسال هوشمند یافت نشد", ""),
	CodeSmartClubTooManyNumbers:         permanentRequest("حداکثر تعداد شماره برای افزودن به باشگاه ارسال هوشمند ۱۰۰ عدد می‌باشد", ""),
	CodeValidationError:                 permanentRequest("خطای اعتبارسنجی", ""),
	CodeForbidden:                       blocked("عدم دسترسی به این متد", providers.ScopeCapability),
	CodeSmartRequestNotFound:            permanentRequest("درخواست ارسال هوشمند یافت نشد", ""),
	CodeSmartRequestInvalidStatus:       permanentRequest("وضعیت درخواست ارسال هوشمند معتبر نیست", ""),
	CodeInvalidOperator:                 permanentRequest("اپراتور انتخابی معتبر نیست", ""),
	CodeNotEnoughCredit:                 blocked("کمبود موجودی", providers.ScopeAccount),
	CodeVoiceGroupNotFound:              permanentRequest("گروه صدا یافت نشد", ""),
	CodeSocialFileInvalid:               permanentRequest("فایل شبکه اجتماعی وجود ندارد یا تایید نشده است یا متعلق به سازمان نیست", ""),
}

func permanentRequest(fa string, st providers.Status) codeInfo {
	return codeInfo{fa: fa, class: providers.ClassPermanent, scope: providers.ScopeRequest, status: st}
}

func permanentTemplate(fa string) codeInfo {
	return codeInfo{fa: fa, class: providers.ClassPermanent, scope: providers.ScopeTemplate}
}

func blocked(fa string, scope providers.ErrorScope) codeInfo {
	return codeInfo{fa: fa, class: providers.ClassAccountBlocked, scope: scope}
}

func transient(fa string) codeInfo {
	return codeInfo{fa: fa, class: providers.ClassTransient, scope: providers.ScopeAccount}
}

func outsideWindow(fa string) codeInfo {
	return codeInfo{fa: fa, class: providers.ClassOutsideWindow, scope: providers.ScopeAccount}
}

// Description returns the guide's Persian description of c, or "" for an
// undocumented code.
func (c StatusCode) Description() string { return codes[c].fa }

// Known reports whether c is in the guide's status code table.
func (c StatusCode) Known() bool {
	_, ok := codes[c]
	return ok
}

// String returns the decimal code.
func (c StatusCode) String() string { return strconv.Itoa(int(c)) }

// ErrorCode is the namespaced providers.Error.Code for c, e.g.
// "pishgamrayan.66".
func (c StatusCode) ErrorCode() string { return codePrefix + strconv.Itoa(int(c)) }

const codePrefix = "pishgamrayan."

// classify maps a statusCode returned by ep to nil (ep's success) or a
// *providers.Error per the table above. A code that is not in the table,
// or that means success only for another method, is "unexpected": for an
// endpoint that sends or creates something (endpoint.mutating) the call may
// or may not have taken effect, so it is ClassAmbiguous; for a read it is
// ClassTransient. Both use ScopeAccount.
func classify(ep endpoint, c StatusCode) *providers.Error {
	if slices.Contains(ep.success, c) {
		return nil
	}
	info, ok := codes[c]
	if !ok || info.success {
		msg := "unexpected statusCode " + c.String() + " from " + ep.name
		if ok {
			msg += " (" + info.fa + ")"
		}
		class := providers.ClassTransient
		if ep.mutating {
			class = providers.ClassAmbiguous
		}
		return &providers.Error{Class: class, Scope: providers.ScopeAccount, Code: c.ErrorCode(), Message: msg}
	}
	return &providers.Error{
		Class:   info.class,
		Scope:   info.scope,
		Code:    c.ErrorCode(),
		Message: info.fa,
		Status:  info.status,
	}
}
