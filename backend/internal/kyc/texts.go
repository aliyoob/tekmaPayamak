package kyc

import (
	"crypto/sha256"
	"encoding/hex"
)

// Versioned texts the customer accepts (kyc_consents stores the version and
// the SHA-256 of the text). A new wording gets a new version; the old
// acceptance stays on record. The texts are placeholders until the legal
// review of plan §16.3 and must then change version.

// Consent kinds (kyc_consents.kind).
const (
	ConsentInquiry        = "inquiry"
	ConsentCompanyInquiry = "company_inquiry"
	ConsentCommitment     = "commitment"
)

// InquiryConsentVersion / InquiryConsentText: consent to the level-1
// inquiries (submitKycPerson).
const InquiryConsentVersion = "1405-09-v1"

const InquiryConsentText = `با ثبت این اطلاعات به تکما پیامک اجازه می‌دهم کد ملی، تاریخ تولد، شماره موبایل صاحب حساب و کد پستی مرا برای احراز هویت، از راه سرویس‌دهنده استعلام مجاز، از سامانه‌های ثبت احوال، شاهکار و پست استعلام کند. این اطلاعات رمزنگاری‌شده و فقط برای احراز هویت و الزامات قانونی نگهداری می‌شود.`

// CompanyConsentVersion / CompanyConsentText: consent to the legal entity
// inquiry (submitKycCompany).
const CompanyConsentVersion = "1405-09-v1"

const CompanyConsentText = `با ثبت شناسه ملی به تکما پیامک اجازه می‌دهم اطلاعات ثبتی، وضعیت و صاحبان امضای مجاز شرکت را از سامانه اشخاص حقوقی استعلام کند و نمایندگی مرا با فهرست صاحبان امضا تطبیق دهد.`

// CommitmentVersion / CommitmentText: the commitment letter of level 2,
// signed with a one-time code to the owner's mobile (acceptCommitment).
const CommitmentVersion = "1405-09-v1"

const CommitmentText = `تعهدنامه استفاده از خدمات تکما پیامک

اینجانب، دارنده این حساب کاربری (یا نماینده قانونی شرکتی که حساب به نام آن است)، متعهد می‌شوم:

۱. فقط به گیرندگانی پیام بفرستم که پیش‌تر رضایت خود را برای دریافت آن اعلام کرده‌اند و مصوبه ۳-۲۷۰ کمیسیون تنظیم مقررات ارتباطات و دیگر مقررات ارسال پیامک را رعایت کنم.
۲. محتوای پیام‌ها خلاف قوانین جمهوری اسلامی ایران، شئون اخلاقی و حقوق اشخاص نباشد و از ارسال پیام فریبنده، کلاهبرداری و فیشینگ، تبلیغ کالا و خدمات غیرمجاز و هرزنامه خودداری کنم.
۳. در پیام‌های تبلیغاتی امکان انصراف («لغو۱۱») را فراهم کنم، درخواست‌های انصراف را بی‌درنگ اجرا کنم و پیام تبلیغاتی را فقط در بازه زمانی مجاز بفرستم.
۴. اطلاعات و مدارک هویتی که ارائه کرده‌ام درست و متعلق به خودم (یا شرکتی که نماینده آن هستم) است و هر تغییر در آن‌ها را بی‌درنگ اطلاع دهم.
۵. نگهداری از رمز عبور، کلیدهای API و دسترسی همکارانم بر عهده من است و مسئولیت همه پیام‌هایی که از این حساب فرستاده می‌شود با من است.
۶. می‌پذیرم که در صورت تخلف یا شکایت، تکما پیامک ارسال را متوقف یا حساب را مسدود کند و طبق قانون مشخصات مرا به مراجع ذی‌صلاح، از جمله پلیس فتا، اعلام کند.

این تعهدنامه با وارد کردن کد یک‌بارمصرفی که به شماره موبایل صاحب حساب فرستاده می‌شود امضا می‌شود و در حکم امضای الکترونیکی من است.`

// textHash is the hex SHA-256 of a consent text.
func textHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// Notification texts (Persian; notify.Event Title/Body).
const (
	titleVerified1      = "احراز هویت پایه انجام شد"
	bodyVerified1       = "حساب شما در سطح ۱ احراز شد؛ اکنون می‌توانید کیف پول را شارژ کنید و پیامک بفرستید."
	titleVerified2      = "احراز هویت کامل انجام شد"
	bodyVerified2       = "حساب شما در سطح ۲ احراز شد و همه امکانات پنل برایتان باز است."
	titlePending        = "پرونده احراز هویت در صف بررسی"
	bodyPending         = "پرونده شما برای بررسی کارشناس ارسال شد؛ نتیجه را از همین‌جا خبر می‌دهیم."
	titleRejected       = "احراز هویت تأیید نشد"
	titleCompanyOK      = "اطلاعات شرکت تأیید شد"
	bodyCompanyOK       = "اطلاعات شرکت در سامانه اشخاص حقوقی تأیید شد."
	titleCompanyFailed  = "اطلاعات شرکت تأیید نشد"
	titleDocRejected    = "مدرک احراز هویت رد شد"
	titleLevel2Rejected = "درخواست احراز کامل تأیید نشد"
)
