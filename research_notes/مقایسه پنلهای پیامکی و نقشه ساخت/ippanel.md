# IPPanel (آی پی پنل) / Mediana (مدیانا): Competitor Profile

Research date: 2026-12-01. Every live page, HTTP header, DNS record, bundle string and package statistic below was retrieved on that date unless another date is given. "Panel bundle" means the production JavaScript bundle of the IPPanel web panel, https://ippanel.com/assets/index-DJB-_Bv4.js (the hash will change on redeploys). Edge API docs are cited at their GitHub source (github.com/ippanelcom/Edge-Document), which is what docs.ippanel.com and ippanelcom.github.io/Edge-Document render.

Naming used below: **IPPanel** is the platform and panel at ippanel.com, with the Edge API at edge.ippanel.com. **Mediana** is the consumer brand (mediana.ir) that now fronts the same platform. **ippanel.co** is a separate marketing and reseller site run by another company (see Q1).

---

## Q1. Business model, corporate identity, and which brands run on IPPanel

### Takeaway
IPPanel is both a direct SMS seller and a multi-level white-label reseller platform. The reseller tree is built into the API: the root user is "ippanel" (id 1), with resellers nested under it. Since about late 2025 the operating company sells directly under the **Mediana (مدیانا)** brand, which shares ippanel.com's DNS and CDN IPs and logs users into ippanel.com. The ".co" site belongs to a different company, Farzam Avazeh Communications (ارتباطات فرزام آوازه). That company also runs FarazSMS, and FarazSMS's own panel now runs on a separate platform (IranPayamak), not on IPPanel Edge. Most white-label resellers cannot be identified from public data because the rebranding removes IPPanel marks.

### Cited Findings
**Business model: direct and reseller**
- The Edge API has a "User" module that is "available only to resellers… to manage and query information related to their downstream users". It covers registering users, listing them, reading their tariffs, the parents tree, and their KYC documents. — [Edge docs: user/index.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/user/index.md)
- The sample `GET /api/user/parents_tree` response shows `tree: [{id:1, username:"ippanel", is_reseller:"yes"}, {id:464,"res1"}, {id:8555,"res2"}, {id:98798,"res3"}]`. This is a multi-level reseller chain rooted at the "ippanel" account. — [Edge docs: parents-tree.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/user/parents-tree.md)
- The Edge auth docs say the login endpoints are needed only "if you are a reseller and plan to implement the registration/login flow inside your own system". Regular users authenticate with an API key. — [Edge docs: auth/index.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/auth/index.md)
- The panel bundle references `https://reseller.ippanel.com` and has i18n keys `Agency_Profit:"سود نمایندگی"` (reseller profit) and `Wallet:"کیف پول ادمین"` (admin wallet), plus the endpoint `/v1/api/user/partner`. — [Panel bundle](https://ippanel.com/assets/index-DJB-_Bv4.js)
- The ippanel.co reseller page describes the white-label offer:
  - Full rebranding, so "no name or trace of us" appears in sub-panels.
  - The reseller's own logo, contact details and bank account.
  - The reseller's own payment gateway, or a public one.
  - The reseller's own domain or subdomain.
  - Unlimited panel creation.
  - The reseller sets its own SMS and line prices and keeps 100% of panel-sale revenue with no commission.
  - The reseller supports its own sub-users.
  - A 10-day unconditional money-back guarantee.
  - Free shared and dedicated lines for sub-users.
  
  — [ippanel.co/reseller](https://ippanel.co/reseller/)
- The WP SMS plugin's IPPanel gateway source says: "Many Iranian SMS resellers run their panel on IPPanel, and their users are moving to this API [Edge]". — [WP SMS gateway class-wpsms-gateway-ippanel.php](https://plugins.svn.wordpress.org/wp-sms/trunk/includes/gateways/class-wpsms-gateway-ippanel.php)
- Mediana sells directly to SMBs. It offers a free "Basic" tier, paid annual or monthly plans, and a 14-day free subscription trial. — [mediana.ir/sms](https://mediana.ir/sms/); [mediana.ir bulk-SMS page](https://mediana.ir/services/social-networks/)

**IPPanel and Mediana: same operator**
- mediana.ir uses `ns1.ippanel.com` and `ns2.ippanel.com` as nameservers. It resolves to the same ArvanCloud IPs as ippanel.com and edge.ippanel.com (185.143.233.64 and 185.143.234.64). — [DNS over HTTPS: mediana.ir NS](https://cloudflare-dns.com/dns-query?name=mediana.ir&type=NS); [ippanel.com A](https://cloudflare-dns.com/dns-query?name=ippanel.com&type=A)
- The mediana.ir homepage links to `ippanel.com/login`, and its nav menu has an item labelled "آی پــــی پــنل" (IPPanel). — [mediana.ir](https://mediana.ir/)
- The IPPanel panel bundle has a "Mediana WordPress plugin" page (`/developers/plugins/mediana`, "افزونه جامع وردپرس مدیانا") and the string "پشتیبانی مستقیم مدیانا" (direct Mediana support). — [Panel bundle](https://ippanel.com/assets/index-DJB-_Bv4.js)
- Mediana's logo files are under `wp-content/uploads/2025/10/` ("Logo-mediana-new"). This points to a brand refresh around October 2025. — [mediana.ir](https://mediana.ir/)
- Third-party Composer packages describe the two names as one service: "Classified Mediana(IPPanel) sms API" (yiiman/mediana-sms) and "Mediana sms api doc…" with `Authorization: "AccessKey your-api-key"` (mhd-jalilvand/mediana-php). — [Packagist search "ippanel"](https://packagist.org/search/?q=ippanel)
- The WP SMS Mediana gateway notes that Mediana used to run an "old SOAP service at panel.mediana.ir" that "is no longer documented and no longer loads". The current Mediana API is a REST API at api.mediana.ir. — [WP SMS class-wpsms-gateway-mediana.php](https://plugins.svn.wordpress.org/wp-sms/trunk/includes/gateways/class-wpsms-gateway-mediana.php)

**Company facts: Mediana (the operator of ippanel.com)**
- Timeline from the About page:
  - 1391 (2012/13): activity started.
  - 1393 (2014/15): the "سامانه پیامکی مدیانا" (Mediana SMS platform) launched.
  - 1397 (2018/19): became a knowledge-based company (دانش‌بنیان).
  - 1401 (2022/23): infrastructure modernized and integrated.
  
  — [mediana.ir/about-us](https://mediana.ir/about-us/)
- Sadegh Mohammadi (صادق محمدی) is listed as co-founder and CEO. — [mediana.ir/about-us](https://mediana.ir/about-us/)
- Address: Tehran, above Valiasr intersection, corner of Shahid Balavar alley, Prof. Hesabi building, No. 1471, 8th floor. Phone: 90000089. Email: info@mediana.ir. The footer shows a Communications Regulatory Authority (تنظیم مقررات و ارتباطات رادیویی) badge. — [mediana.ir/about-us](https://mediana.ir/about-us/)
- Scale claims are inconsistent across Mediana's own pages:
  - Homepage: "402+ thousand active customers", "2.5+ billion messages sent in 1403", "14+ years", "127+ large campaigns". — [mediana.ir](https://mediana.ir/)
  - About page: "380+ thousand" active customers and "12+ years". — [mediana.ir/about-us](https://mediana.ir/about-us/)
  - SMS page: "2,000,000+ SMS per day", "20,000 SMS per minute" send speed, and "50,000+ dedicated and shared sender numbers". — [mediana.ir/sms](https://mediana.ir/sms/)
- ippanel.com was registered on 2014-02-16 through OnlineNIC and expires 2027-02-16. Its nameservers are ns1 and ns2.ippanel.com. — [ICANN lookup ippanel.com](https://lookup.icann.org/en/lookup?name=ippanel.com) (queried via whois.verisign-grs.com)

**ippanel.co: a different company, linked to FarazSMS**
- The ippanel.co footer says: "All rights belong to شرکت ارتباطات فرزام آوازه (Farzam Avazeh Communications Co.), registration no. 56183". Address: Tehran, Gandhi, Valiasr No. 2313, 6th floor. Phone: 021-91300036. — [ippanel.co/price](https://ippanel.co/price/)
- The ippanel.co signup page claims "14+ years of activity", "9+ years of legal eNamad", and licenses from the Ministry of Culture and Islamic Guidance and the national computer guild (نظام صنفی رایانه‌ای). — [ippanel.co/buy](https://ippanel.co/buy/)
- The ippanel.co/log login form posts to `https://ippanel.com`, and its "reseller demo" links point to ippanel.com. — [ippanel.co/log](https://ippanel.co/log/); [ippanel.co/reseller-demo.htm](https://ippanel.co/reseller-demo.htm)
- ippanel.co, farazsms.com, panel.farazsms.com, ipsend.ir, iranpayamak.com and api.iranpayamak.com all resolve to the same ParsPack IP, 185.239.1.100. — [DNS: farazsms.com](https://cloudflare-dns.com/dns-query?name=farazsms.com&type=A); [DNS: ippanel.co](https://cloudflare-dns.com/dns-query?name=ippanel.co&type=A); [DNS: iranpayamak.com](https://cloudflare-dns.com/dns-query?name=iranpayamak.com&type=A)
- The FarazSMS panel (panel.farazsms.com, a React app) calls `https://api.iranpayamak.com` and `https://chunk.iranpayamak.com`. It does not reference edge.ippanel.com and has no `sending_type` strings. — [panel.farazsms.com](https://panel.farazsms.com/)
- The WP SMS FarazSMS gateway also uses `https://api.iranpayamak.com/ws/v1/...` (`account/balance`, `sms/simple`, `sms/pattern`), and its tariff link is iranpayamak.com/price. — [WP SMS class-wpsms-gateway-farazsms.php](https://plugins.svn.wordpress.org/wp-sms/trunk/includes/gateways/class-wpsms-gateway-farazsms.php)
- ippanel.co ran an article (dated 1401/05/31) titled "What is ippanel?". It tells readers how to "identify the original ippanel source": the original source must have lower tariffs than its sub-resellers. It also says resellers may freely present themselves as the main reseller. — [ippanel.co/what-is-ippanel](https://ippanel.co/what-is-ippanel/)
- An advertorial on gadgetnews.net calls IPPANEL one of the most complete SMS "sources" (سورس) in Iran. It says resellers can set their own brand, logo, phone and bank accounts, and earn from panel sales plus margin on sub-user top-ups. — [gadgetnews.net](https://gadgetnews.net/530522/ippanel-main-system-of-the-sms-panel/)

### Inferences
- **Model.** IPPanel/Mediana is a vertically integrated aggregator. It holds the operator connections and number banks and sells two ways:
  - Directly, to SMBs, through Mediana plans and the ippanel.com panel.
  - Wholesale, through a multi-level reseller tree. Each node can rebrand fully, set its own prices, and create sub-resellers. Resellers do not run their own copy of the software; they are tenants of the hosted IPPanel panel, which is reachable via the reseller's domain or subdomain.
  
  The registration API, the ACL "packages", per-user tariffs and number assignment are the reseller toolkit.
- **Mediana vs IPPanel.** The evidence points to one company (Mediana) whose original SMS product was the Mediana panel (panel.mediana.ir, SOAP) and whose reseller/white-label platform was IPPanel. In 2025 the brands were consolidated: Mediana is the customer-facing brand and IPPanel is the platform, panel and reseller brand. The shared DNS, the shared CDN IPs and the Mediana plugin inside the IPPanel panel are strong evidence. No legal statement of the relationship was found, so this remains an inference.
- **ippanel.co.** Farzam Avazeh (FarazSMS's company, which hosts ippanel.co, farazsms.com and iranpayamak.com on one IP) appears to have been a large top-level IPPanel reseller. It uses the "ippanel" name as a marketing domain (registered 2016) that sends logins to ippanel.com. Its "how to identify the original source" article suggests the two companies compete for the brand. FarazSMS itself has moved its own customers to the in-house IranPayamak platform. A new competitor should not treat FarazSMS as "an IPPanel brand" as of Dec 2026.
- **Brand evidence summary:**

  | Brand | On IPPanel? | Evidence |
  |---|---|---|
  | Mediana | Yes (official brand) | Shared DNS and IPs; Mediana plugin inside the IPPanel panel |
  | ippanel.co (Farzam Avazeh) | Markets and resells IPPanel panels | Login form posts to ippanel.com |
  | FarazSMS | No longer | Panel and API run on IranPayamak |
  | ipsend.ir | Undetermined | Linked from ippanel.co; same host as FarazSMS |

### Gaps
- No legal registration name or national ID was found for the company behind Mediana and ippanel.com. The eNamad/Samandehi pages were not retrieved.
- No public list of white-label resellers on IPPanel exists. Rebranding hides them, and reseller domains could not be enumerated without access to the platform.
- It is not verified whether FarazSMS ever ran on IPPanel. This is plausible given the ownership of ippanel.co, but no archived evidence was retrieved.
- No independent figures exist on the reseller count or the direct-vs-reseller revenue split.

---

## Q2. Product catalog (including 2025–2026 additions)

### Takeaway
SMS is still the core: bulk, pattern/OTP, P2P, inbound, and very rich geo- and demographic-targeted sends from number banks. Mediana has expanded into an omnichannel suite:
- Voice OTP, VoIP and cloud telephony.
- Bale and Rubika messenger lines with multimedia.
- Email.
- An omnichannel fallback API.
- AI-driven campaign products: Targeta, Magneta, Leada/Lida, Loca.
- Behavior-based "smart" sending.
- Date-driven "journeys" and a CDP/e-commerce journey API.
- A web tracker and link analytics.
- Chat and chatbot.

### Cited Findings
**SMS sending types in the Edge API.** These are values of `sending_type` on `POST /api/send`. — [Edge docs: send/index.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/send/index.md)
- `webservice`
- `peer_to_peer` (many messages to many recipients)
- `peer_to_peer_file`
- `postal_code`
- `country` (province, county or city)
- `job` (business categories)
- `keyword` (Excel mail-merge)
- `keyword_phonebook`
- `phonebook`
- `pattern`
- `file`
- `votp` (Voice OTP)
- URL/GET send
- Cancel scheduled send
- Calculate price

**Targeting dimensions**
- Country/postal sends filter on:
  - Province, county or city ID, or the first 2–5 digits of a postal code.
  - Gender (0 all, 1 male, 2 female).
  - Birth-year range in the Jalali calendar (1300–1410).
  - Number bank `all`, or `white` (excludes the blacklist).
  - Mobile prefix (2–6 digits).
  - Per-operator slices (`mci`, `irancell`, `other` with `start`/`size`).
  
  — [Edge docs: country/index.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/send/country/index.md); [postalcode.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/send/postalcode.md)
- Job sends target main and sub job categories with per-operator slices (operator IDs: 1 MCI, 2 Irancell, 13 others). The sample senders are bank lines such as `+98BANK` and `+98PRO`. — [Edge docs: jobs/index.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/send/jobs/index.md)
- Panel send routes:
  - `/send-sms/quick`, `phonebook`, `file`, `keyword`, `peer-to-peer`, `postalcode`, `city-province`
  - `/send-sms/map` (select a geographic area on a map)
  - `/send-sms/business` (jobs)
  - `/send-sms/tower-irancell` (Irancell BTS tower)
  - `/send-sms/smart` (behavioral)
  
  The i18n strings include "ارسال دکل همراه اول" (send by MCI tower) and "دکل ایرانسل" (Irancell tower). — [Panel bundle](https://ippanel.com/assets/index-DJB-_Bv4.js)
- Behavioral "smart" sending (ارسال رفتارمحور) is described as "smart sending to the most suitable contacts based on their interests and behavior". The tariff note says this method costs "3× the base tariff", currently shown with a "50% special discount". — [Panel bundle](https://ippanel.com/assets/index-DJB-_Bv4.js)

**AI campaign products**
- The panel bundle defines campaign types "تارگتا" (Targeta), "مگنتا" (Magneta), "لیدا" (Leada/Lida) and "لوکا" (Loca), labelled "مبتنی بر هوش مصنوعی" (AI-based). — [Panel bundle](https://ippanel.com/assets/index-DJB-_Bv4.js)
  - **Magneta** (online product): "AI link analysis" and "SMS text suggestion".
  - **Lida** (lead acquisition): "SMS text generation with AI" and "identifying the target audience by AI". Its CTA channels are Bale, Rubika, Telegram and Instagram.
  - Matching panel routes: `/campaigns/targeta/*`, `/campaigns/online-product/*`, `/campaigns/offline-product/*`, `/campaigns/lead_acquisition/*`.

**Messengers**
- The panel has `/buy-line/bale-line-settings`. The bot ID must end in "bot". Multimedia upload (jpg, png, gif, mp4, …) is "only possible on Bale and Rubika messengers". Messenger pricing is shown "with 15% special discount". — [Panel bundle](https://ippanel.com/assets/index-DJB-_Bv4.js)
- The Mediana API has `/Messenger/v1/send/otp`, `/send/message` and `/send/pattern`. — [Mediana OpenAPI spec](https://developer.mediana.ir/spec/en)

**Voice**
- Edge offers the `votp` sending type. The sample user tariff lists the operator "پیام صوتی کد فعالسازی" (voice activation-code message). — [Edge docs: votp.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/send/votp.md); [user-tariff.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/user/user-tariff.md)
- The Mediana API has `POST /Voip/v1/send/otp` (OTP via a VoIP call). — [Mediana OpenAPI spec](https://developer.mediana.ir/spec/en)
- Mediana lists "تلفن گویای ابری" (cloud IVR/telephony) as a service. — [mediana.ir/about-us](https://mediana.ir/about-us/)
- The ippanel.co reseller page mentions voice SMS, VoIP telephony and a "number-storing device" (دستگاه ذخیره شماره). — [ippanel.co/reseller](https://ippanel.co/reseller/)

**Email, omnichannel, CDP and chat**
- Email service: unlimited sender addresses, scheduled or gradual sending, replies, folders, auto-responder, blacklist and templates. — [mediana.ir/services/email](https://mediana.ir/services/email/)
- API endpoints: `/Email/v1/send/message`, `/send/pattern`. — [Mediana OpenAPI spec](https://developer.mediana.ir/spec/en)
- Omnichannel API: `/omnichannel/v1/send/otp|normal|pattern` sends "via multiple channels (SMS, Messenger, Email) based on user defined priority and configuration", with `/omnichannel/v1/status/{id}`. — [Mediana OpenAPI spec](https://developer.mediana.ir/spec/en)
- CDP marketing API:
  - `/journey/v1/e-commerce/order|signup|products` and `my-journeys`.
  - Web tracker: `/webtracker/v1/webtracker-script` and `/stats`.
  - Error 1048, "WebEngage is not enabled", implies a WebEngage integration.
  
  — [Mediana OpenAPI spec](https://developer.mediana.ir/spec/en)
- Chat and chatbot: "online chat and chatbot… AI and machine learning", with escalation to a human agent. — [mediana.ir messengers/chat page](https://mediana.ir/%d9%be%db%8c%d8%a7%d9%85-%d8%b1%d8%b3%d8%a7%d9%86-%d9%87%d8%a7/)

**Link tracking and analytics**
- Panel endpoint `/v1/api/panel/link_tracker`. The i18n text says "this link is created specifically for this send; do not copy it into other sends". This is a per-send tracked link. — [Panel bundle](https://ippanel.com/assets/index-DJB-_Bv4.js)
- Paid plans list "ابزار تحلیل لینک" (link analysis tool), "ابزار تحلیل وب سایت" (website analytics) and an AI assistant: 10 uses on Standard, unlimited on higher plans. — [mediana.ir bulk-SMS pricing](https://mediana.ir/services/social-networks/)
- Panel string: "upgrade your plan to access UTM analytics settings". — [Panel bundle](https://ippanel.com/assets/index-DJB-_Bv4.js)

**Lines and number types**
- Panel line routes: `/buy-line/ready-line`, `customized-line`, `personalized-line-settings`, `request-service-line` and `pre-invoice`, plus `/line-management`. API endpoints: `/v1/api/line/pricing`, `/line/inquiry`, `/line_pool/list`, `/line_service/get_require_documents`, `/numbers/agreement-list` and `/numbers/assign-agreement`. — [Panel bundle](https://ippanel.com/assets/index-DJB-_Bv4.js)
- The sample tariff in the Edge docs lists these line or operator classes: 1000, 2000, 3000, 50001–50009, 50004, fixed line (خط ثابت), BTS, a 998… range, and voice OTP. — [Edge docs: user-tariff.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/user/user-tariff.md)
- Reseller tariff rows cover operator lines 50001, 50002 (shared), 50004, 50009, 1000, 2000, 3000, 9000, 021, BTS tower, "999 and EVENT", and "per 30 seconds voice message". — [ippanel.co/reseller](https://ippanel.co/reseller/)
- "Service line" (خط خدماتی) lets users send to blacklisted (opted-out of ads) numbers. It is "offered to all users without documents". — [ippanel.co/lab](https://ippanel.co/lab/)

**Timeline of 2025–2026 changes**

| Date | Change | Source |
|---|---|---|
| 2025-04-20 | GitHub org "ippanelcom" and the Edge-Document repo created | [GitHub ippanelcom](https://github.com/ippanelcom) |
| 2025-05 / 2025-06 | New SDKs and the n8n node published | [GitHub ippanelcom](https://github.com/ippanelcom) |
| 2026-07-11 | Edge docs last updated | [GitHub ippanelcom](https://github.com/ippanelcom) |
| ~Oct 2025 | Mediana brand refresh (logo upload date) | [mediana.ir](https://mediana.ir/) |
| Undated, current as of 2026-12 | 14-day free trial and subscription plans | [mediana.ir/sms](https://mediana.ir/sms/) |

### Inferences
- The product direction is "SMS panel → SMB customer-engagement suite". It looks like WebEngage- or Najva-style marketing automation layered on SMS, with AI copy generation, messenger and email fallback, and a CDP. The geo, BTS and job number banks remain a strong advertising-SMS moat that pure-API competitors (e.g. Kavenegar) do not emphasize.
- The ".co" feature list (polls, lotteries, code reader, appointments, installment reminders, business cards) describes the legacy IPPanel panel. Some of these appear in the new React panel under "Secretary" (منشی) and "Smart processes". Others, such as polls and contests, are referenced only minimally in the bundle ("contest" appears twice, "نظرسنجی" once). See Q3.

### Gaps
- No public info was found on whether IPPanel/Mediana offers SMPP or international (non-Iran) SMS today. The legacy lab page links an "international" Postman collection, but no current endpoint was found.
- Voice-message (non-OTP) broadcasting is not documented in Edge. The Mediana voice-message service page returns 404 ([mediana.ir/services/voice-message](https://mediana.ir/services/voice-message/)).
- No standalone URL-shortener product page was found. Link tracking exists only inside sends.

---

## Q3. Web panel features

### Takeaway
The current panel (a React SPA at ippanel.com) is feature-dense. It covers:
- Contacts with custom fields, blacklist, and a number-registration device.
- Many send modes.
- Campaigns, journeys and "secretaries" (keyword auto-reply and processing bots).
- Sub-users ("colleagues") with access control.
- API keys with API-call logs.
- 2FA (Google Authenticator or SMS).
- KYC documents, tariffs, wallet with gift codes, plans, and tickets, including an AI ticket endpoint.
- A reseller back office.

Webhook management was not found anywhere.

### Cited Findings
All panel facts below come from route paths and i18n strings in the [Panel bundle](https://ippanel.com/assets/index-DJB-_Bv4.js) unless another source is given.
- **Contacts:**
  - Routes: `/contacts/all-contacts`, `/contacts/all-groups`, `/contacts/blacklist`, `/contacts/manage-more-features`.
  - `/contacts/registration-device` ("دستگاه ثبت شماره", a number-capture device).
  - `/contacts/cancel_11`, which is likely the "11" opt-out handling. The exact semantics were not verified.
  - API: `/v1/api/phonebooks`, `/phonebooks/options` (custom fields), `/phonebooks/blacklist`, `/phonebooks/devices`.
  - Edge also documents phonebook and number import/export with a sample import file, plus custom "options" per contact. — [Edge docs tree: phonebook/*](https://github.com/ippanelcom/Edge-Document/tree/HEAD/docs/phonebook)
- **Scheduling and drafts:**
  - Every send accepts `send_time` (UTC), and scheduled sends can be cancelled. — [Edge docs: webservice.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/send/webservice.md)
  - Drafts and draft groups have full CRUD. — [Edge docs: draft/*](https://github.com/ippanelcom/Edge-Document/tree/HEAD/docs/draft)
  - Predefined messages and groups: `/predefined-messages`.
- **Journeys (periodic or date-based):**
  - `/journeys/create`, described as "ساخت پیام زمانبندی شده" (build a scheduled message).
  - Info text: "the basis of 'N days before' is the date stored in the 'date attribute'". This covers birthday and anniversary-type automation.
- **Secretary (منشی) and smart processes:**
  - Types: keyword-sensitive secretary, code-reader secretary (کدخوان), received-messages secretary, redirector (منشی انتقال‌دهنده) with "transfer to email", and subscription secretary.
  - The subscription secretary "joins or unsubscribes the contact on detecting a keyword". Example: "12" joins a 12th-grade group and sends a package.
  - Secretaries have an expiry date.
  - Routes: `/secretary/keywords/*`, `/secretary/received-message/*`, `/secretary/redirector/*`, `/secretary/subscription/*`, `/smart-process/create`.
- **Polls, contests and lotteries:**
  - The legacy ippanel.co feature table lists poll and lottery, advanced SMS contest, gift code, code reader, smart appointment booking, occasion SMS, installment reminder, auto-responder, business-card SMS, SMS analyzer/filter, SMS forwarding, "send from mobile", auto-join phonebook, and "forward incoming traffic to URL". — [ippanel.co/price](https://ippanel.co/price/)
  - In the new React bundle, "contest" appears only twice and "قرعه" (lottery) twice. No dedicated route was found.
- **Reports and DLR:**
  - Routes: `/reports`, `/reports/archive-details`, `/inbox`.
  - API: `/report/new_list`, `bulk_stats`, `by_bulk`, `recipients`, `export_recipients`, `archive_list`, `archive_bulk_stats`, `systemic_list`, `messages-inbox`.
  - Bulk states: 0 creating, 1 created/in monitoring queue, 2 sending, 3 rejected by monitoring, 4 invalid recipients, 5 in send queue, 6 sent, 7 cancelled, 8 insufficient credit, 9 system error. — [Edge docs: outbox-report.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/report/outbox-report.md)
  - Per-recipient `message_status`: 0 sent to operator, 1 operator received, 2 delivered, 3 not delivered, 4 blacklisted. — [Edge docs: bulk-recipient.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/report/bulk-recipient.md)
  - The "monitoring queue" and "rejected by monitoring" states show that bulk/marketing content goes through human or automated moderation before sending. Pattern sends skip this: ".co" says pattern sends are "without monitoring… under 3 seconds". — [ippanel.co/lab](https://ippanel.co/lab/)
- **Sub-users ("colleagues"):**
  - Routes: `/colleagues`, `/colleagues/create`, `/colleagues/create-access`, `/colleagues/update-access`.
  - Strings: "افزودن همکار" (add colleague), "وضعیت همکاری" (colleague status).
- **Reseller hierarchy and pricing control:**
  - The Edge user API covers create, list, show, update, check-exist, tariff, parents tree and documents.
  - Packages are ACL roles with `price`, `special_disc`, `min_sms_charge`, `acl_type` user/reseller, `acl_role_type_registration` online/webservice, and `expire_time`.
  - Number assignment uses `send`/`gets` (receive) flags per user.
  
  — [Edge docs: list-packages.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/package/list-packages.md); [assign-number.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/numbers/assign-number.md)
- **KYC at registration:** `national_code`, `mobile_number` and `birth_date` are required. The mobile "must belong to the same person as the provided national ID" and the birth date "must exactly match the official national registry". This is a Shahkar-style identity match. — [Edge docs: register-user.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/user/register-user.md)
- **Excel import:** keyword sends take `files[]` (xlsx) with `{ex_B}`-style column placeholders. Phonebook import/export is also available. — [Edge docs: keyword.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/send/keyword.md)
- **API key management:**
  - Routes: `/developers/api-keys`, `/developers/api-calls` ("فراخوان های API", an API call log), `/developers/documents`, `/developers/plugins`.
  - API keys "do not expire", but sensitive endpoints such as password change and API-key creation require a login token. — [Edge docs: index.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/index.md)
- **2FA:**
  - Login returns `method` of `ga` (Google Authenticator), `sms` (OTP) or `login` (no 2FA). — [Edge docs: login.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/auth/login.md)
  - The panel has a 2FA activate/deactivate UI under "تنظیمات امنیتی" (security settings).
- **IP whitelist:**
  - Mediana marketing claims "IP Whitelisting / Rate Limits". — [mediana.ir](https://mediana.ir/); [mediana.ir/modules/webservice](https://mediana.ir/modules/webservice/)
  - No IP-whitelist UI string was found in the panel bundle.
- **Webhooks:** the panel bundle contains no "webhook" string, and the Edge docs have no webhook or callback section. Inbound SMS is fetched by polling `messages-inbox` with `from_id`. — [Edge docs: inbox-report.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/report/inbox-report.md)
- **Wallet and billing:**
  - Routes: `/wallet/credit`, `/wallet/transactions`, `/plans` (upgrade).
  - Gift code / gift charge ("discount added as gift charge to wallet").
  - "Authorized payers" (`/profile/settings/add-authorized-payer`).
  - Per-send payment method: "if paying by a method other than wallet, the send happens 20 minutes after payment".
- **Support:** `/support/tickets`, `/support/create-suggestion-request`, plus the API endpoints `/v1/api/ticket/ai` and `/ticket/feedback`. The Edge ticket API is create, list, show and reply. — [Edge docs: ticket/*](https://github.com/ippanelcom/Edge-Document/tree/HEAD/docs/ticket)
- **Dashboard and quick access:** `/dashboard`, `/v1/api/panel/quick_access`, `/panel/banners`.
- **PWA hints:** the panel HTML has `apple-mobile-web-app-capable`, maskable icons and `theme-color #0cbf95`. — [ippanel.com](https://ippanel.com/)

### Inferences
- The panel has broad coverage of SMB marketing workflows. Two parts are distinctive and hard to copy: the content-moderation pipeline (monitoring queue) and the KYC-gated reseller onboarding.
- **Gaps a newcomer could exploit:**
  - DLR and inbound webhooks.
  - Self-serve IP allow-listing exposed in the UI. Only a marketing claim was found.
  - Transparent API rate limits.
  - A modern conversation inbox. The secretaries are rule-based.

### Gaps
- The bundle was inspected without logging in. The actual screens, sub-user permission granularity, and the reseller back office (reseller.ippanel.com) could not be observed.
- No user-demo screenshots were retrieved.

---

## Q4. API: protocols, versions, auth, endpoints, errors, design quality

### Takeaway
Five API generations are live at the same time:
1. Legacy `ippanel.com/services.jspd`, POST and form-based.
2. `rest.ippanel.com/v1`.
3. `api2.ippanel.com/api/v1`, with an `apikey` header, used by the 2020–2023 SDKs.
4. **Edge**, `edge.ippanel.com/v1/api`, with a raw `Authorization` header (2025+). This is the current IPPanel API.
5. The separate **Mediana API**, `api.mediana.ir`, with an `X-API-KEY` header and a published OpenAPI 3.0 spec.

Edge is JSON-over-HTTP with a single polymorphic `/send` endpoint. Its design is pragmatic but below Twilio-grade: no webhooks, no OpenAPI, inconsistent types and dates, credentials accepted in query strings, and docs with leftover template pages.

### Cited Findings
**1. Edge API (current IPPanel)**
- **Base URL:** `https://edge.ippanel.com/v1`, with endpoints under `/api/...`.
- **Auth:** the header is `Authorization: <token-or-apikey>`. No "Bearer" word is used, although the docs call it a "bearer token".
- **Tokens vs keys:** login tokens are 30–255 characters and valid for 10 hours. API keys never expire, but they don't work on every endpoint.

— [Edge docs: index.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/index.md)

- **Send** (one endpoint, `POST /api/send`, switched by `sending_type`):
  - Returns `{"data":{"message_outbox_ids":[…]},"meta":{"status":true,"message":"انجام شد","message_code":"200-1"}}`.
  - Errors return `meta.status:false` with codes such as `400-1` (invalid credentials or general), `400-2` (validation, with a field→messages `errors` map in Persian) and `422-1` (invalid login request).
  
  — [Edge docs: webservice.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/send/webservice.md); [login.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/auth/login.md)
- **Pattern send:** `sending_type:"pattern"`, `code`, exactly one recipient, a `params` map, and an optional `phonebook` object that saves the recipient into a phonebook with custom fields. — [Edge docs: pattern.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/send/pattern.md)
- **Pattern create:** `POST /api/patterns/normal` with `%var%` delimiters and typed variables (string or integer). Each variable gets `len: 40`. The response has a MongoDB-style `id` and `pattern_status: "pending"`, so patterns need admin approval. Patterns can be shared with sub-users via `is_share`. — [Edge docs: create-pattern.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/pattern/create-pattern.md)
- **URL/GET send:** `GET /api/send/webservice?from=…&to=…&message=…&apikey=…`, or `&username=…&password=…`.
  - Each parameter accepts dozens of aliases. For the key: `api_key`, `apiKey`, `x-api-key`, `token`, `secret`, … For the message: `msg`, `text`, `body`, `sms`, …
  - The alias list for `username` mistakenly repeats `to_number`, `recipient_number`, `target` and `receiver`.
  
  — [Edge docs: url.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/send/url.md)
- **VOTP:** the body is `{"sending_type":"votp","message":"45852","params":{"recipients":["+98912…"]}}`, with one recipient. The notes mention a `from_number` that isn't in the body. — [Edge docs: votp.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/send/votp.md)
- **Reports and inbox:**
  - `POST /api/report/new_list` filters on Unix-timestamp strings.
  - `GET /api/report/recipients?bulk_id=` uses a Laravel-style paginator `meta` (current_page, last_page, per_page, total, path).
  - `POST /api/report/messages-inbox` has a `from_id` cursor for polling new inbound messages.
  
  — [Edge docs: outbox-report.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/report/outbox-report.md); [bulk-recipient.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/report/bulk-recipient.md); [inbox-report.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/report/inbox-report.md)
- **Other documented endpoint families:**
  - Auth: login, SMS OTP, confirm OTP, forgot password, logout, check token.
  - Numbers: list, assign, unassign.
  - Users and packages (reseller only); payment (`GET /api/payment/credit/mine` returns credit, yesterday_credit, gift, gift_expires_at).
  - Tickets, drafts and phonebook (incl. options, import/export).
  - Geo lookups (province, county, city, gender; countryV2 with a count endpoint); job categories.
  - Calculate price (`POST /api/send/calculate-price` returns `mci_price`, `other_price`, `parts`).
  
  — [Edge-Document repo tree](https://github.com/ippanelcom/Edge-Document/tree/HEAD/docs); [calculate-price.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/send/calculate-price.md); [my-credit.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/payment/my-credit.md)
- **Number format:** E.164 everywhere, e.g. `+983000505` and `+989120000000`. — [Edge docs: webservice.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/send/webservice.md)
- **Live behaviour, probed unauthenticated on 2026-12-01:**
  - `GET edge.ippanel.com/v1/api/payment/credit/mine` returns HTTP 401 with `content-type: text/plain; charset=utf-8` and the body `{"data":{"data":null},"meta":{"status":false,"message":"Authorization header is missing","message_parameters":null,"message_code":"","errors":null}}`.
  - CORS is wide open: `access-control-allow-origin: *`, `allow-methods: *`, `allow-headers: *`, `max-age: 5`.
  - `GET /v1/api/panel/api-docs` also returns 401, so the in-panel API docs need auth.
  
  — [edge.ippanel.com](https://edge.ippanel.com/v1/api/payment/credit/mine) (live probe)
- **Panel-only endpoints not in the public docs** (seen in the bundle): `/send/calculate-price-with-coefficient`, `/send/send_draft`, `/send/send_time`, `/campaign`, `/campaign/inquiry`, `/campaign/send_preview`, `/acl/api_key`, `/numbers/have_messenger_line`, `/report/export_recipients`. — [Panel bundle](https://ippanel.com/assets/index-DJB-_Bv4.js)

**2. Legacy REST, api2.ippanel.com (2020–2023 SDKs)**
- Base: `https://api2.ippanel.com/api/v1`. Header: `apikey: <key>`.
- Endpoints:
  - `GET /sms/accounting/credit/show`
  - `POST /sms/send/webservice/single` (`sender`, `recipient[]`, `message`, `description{summary,count_recipient}`)
  - `GET /sms/message/all?message_id=`
  - `GET /sms/message/show-recipient/message-id/{id}`
  - `GET /inbox`
  - `POST /sms/pattern/normal/store`
  - `POST /sms/pattern/normal/send` (`code`, `sender`, `recipient`, `variable{}`)
- SDK error classes map to HTTP 401, 403, 404, 422 and 500.

— [ippanel/php-rest-sdk Client.php](https://github.com/ippanel/php-rest-sdk/blob/master/src/IPPanel/Client.php); [ResponseCodes.php](https://github.com/ippanel/php-rest-sdk/blob/master/src/IPPanel/Errors/ResponseCodes.php)

- It is still alive: on 2026-12-01 an unauthenticated GET returned 401 "Authorization Header malformed or not provided". — [api2.ippanel.com](https://api2.ippanel.com/api/v1/sms/accounting/credit/show) (live probe)

**3. rest.ippanel.com/v1 and services.jspd**
- `rest.ippanel.com/v1` returns a 401 JSON `{"status":"UNAUTHORIZED","code":"401","message":"Unauthorized",…}`, so it is still live. A third-party Mediana package documents "AccessKey" auth for this generation. — [rest.ippanel.com](https://rest.ippanel.com/v1/credit) (live probe); [Packagist mhd-jalilvand/mediana-php](https://packagist.org/packages/mhd-jalilvand/mediana-php)
- `ippanel.com/services.jspd` answers GET with 405 and the Edge-style envelope `{"data":null,"meta":{"status":false,"message":"این متد پشتیبانی نمی شود","message_code":"400-4"}}` plus `cache-control: no-cache, private`. It is still routed, so it presumably accepts POST. — [ippanel.com/services.jspd](https://ippanel.com/services.jspd) (live probe)
- `ippanel.com/class/sms/webservice/send_url.php` (legacy URL send) returns 502. — live probe
- The legacy lab page lists:
  - REST via ApiKey.
  - "Web service without ApiKey" with samples: C++, Node.js, PHP WSDL (SOAP), PHP, VB.NET, C# REST, C# pattern, C#.
  - VOTP and "international" Postman collections.
  - URL pattern guide, login-form sample, error list PDF, pattern guide.
  
  — [ippanel.co/lab](https://ippanel.co/lab/)

**4. Mediana API (api.mediana.ir)**
- OpenAPI 3.0 spec "Mediana API Documentation" v1.0.0 at developer.mediana.ir/spec/en. Auth: `X-API-KEY` header.
- Endpoints:
  - SMS: `POST /sms/v1/send/otp`, `/send/sms`, `/send/pattern`, `/send/array` (P2P).
  - Status: `GET /sms/v1/send-requests/status/{requestId}`, `/status/sms-item/{smsId}`, `/status/sms-list`, `/sms/v1/send-requests/inbox`.
  - Account: `/sms/v1/account/lines`, `/sms/v1/account/balance`.
  - Patterns: `/sms/v1/get/pattern/{code}`, `/get/pattern-title/{title}`.
  - Other channels and services: Messenger, Email, VoIP OTP, Omnichannel, Journey (CDP), Web tracker.
- Error codes are numeric 10xx–11xx. Examples: 1032 no active plan, 1033 plan lacks API, 1034 plan lacks pattern, 1042 insufficient balance, 1043 max receivers, 1047 blacklisted, 1062 "line not usable at this time of day", 1071 "pattern URL detected", 1072 pattern rejected by admin, 1081–1084 postal/national code/mobile/profile not verified.
- Status ints: −3/−2 blacklisted, −1 duplicated, 1 waiting, 2 sending, 4 sent, 5 delivered, 6 cancelled, 7 failed, 8 operator blacklist, 9 sent to operator, 10 undelivered.
- The spec has no webhook or callback definitions and no 429 or rate-limit headers.

— [Mediana OpenAPI spec](https://developer.mediana.ir/spec/en)

- The WP SMS gateway notes add more detail:
  - `/send/sms` takes up to 100 recipients; pattern sends take exactly one.
  - Placeholders use `{{name}}`.
  - Success looks like `{"meta":{"code":"OK"},"data":{"succeed":true,"requestId":…}}`.
  - Errors look like `{"meta":{"code":"BadRequest","errorMessage":…,"errors":[{"errorCode":1042}]}}`.
  - "A 401 has no body at all."
  - New accounts have only shared lines; `"type":"Informational"` picks the shared service line.
  
  — [WP SMS class-wpsms-gateway-mediana.php](https://plugins.svn.wordpress.org/wp-sms/trunk/includes/gateways/class-wpsms-gateway-mediana.php)
- A Postman doc is also at apidoc.mediana.ir, served via Cloudflare. — [apidoc.mediana.ir](https://apidoc.mediana.ir/)

**Rate limits and SMPP**
- Rate limits are claimed in marketing but never quantified. — [mediana.ir/modules/webservice](https://mediana.ir/modules/webservice/)
- No SMPP endpoint or documentation was found in any source.

### Inferences
**Design quality vs Twilio.** Twilio facts here are general knowledge and were not re-verified in this session. Twilio has resource-oriented URLs, consistent typed JSON, per-message status-callback webhooks, numeric error codes with per-code docs pages, a published OpenAPI spec, and 429 semantics. Against that:
- **Edge:**
  - It uses one RPC-style `POST /api/send` with a polymorphic body. The shape of `params` changes by type: an object for webservice, an array for country.
  - Field types are inconsistent: `message_status` is a string "1", and `is_reseller` is true in one place and "yes" in another.
  - Date formats are mixed: UTC "YYYY-MM-DD HH:MM:SS" strings, Unix timestamps as strings, and Jalali birth years.
  - Error messages are only in Persian, and the error codes are coarse ("400-2").
  - JSON is served as `text/plain` on auth errors, and the live 401 shape doesn't match the documented one.
  - Credentials (API key or password) are accepted in GET query strings, which is a security anti-pattern.
  - There are no idempotency keys, no DLR or inbound webhooks, and no OpenAPI spec.
  - Positives: E.164 numbers, an explicit pagination meta, and price calculation before sending.
- **Mediana API:**
  - It is closer to modern practice: an OpenAPI 3.0 spec, a standard header API key, numeric error codes and per-message status.
  - It is still polling-only for DLR, and error 1062 shows that time-of-day sending windows are enforced.
- **Five live generations** give backward compatibility for a huge installed base of plugins. They also mean fragmented documentation and confusion over which base URL a customer should use. Note that WP SMS treats "ippanel" and "mediana" as separate gateways with different APIs.

### Gaps
- There are no authenticated probes, so actual rate limits, the max recipients per Edge webservice call, and real error-code coverage are unverified.
- No full list of Edge `message_code` values is published. Only 200-1, 400-1, 400-2, 400-4 and 422-1 were observed.
- The legacy services.jspd operation list (`op=send`, `pattern`, etc.) was not retrieved. The api.pdf and webservice-error.pdf links on the lab page point to ippanel.com/files/…, which now serves the SPA, and they were not tested.

---

## Q5. SDKs and packages

### Takeaway
There are two official GitHub accounts:
- The legacy `github.com/ippanel` (user account, 2020): PHP, Python and Go SDKs for api2.
- The new `github.com/ippanelcom` (2025): Go, Laravel, Node, Python, n8n and the docs.

Adoption is modest. The largest is the legacy PHP SDK at about 51.6k Packagist installs. The new SDKs have 1–14 stars and mostly single-burst commit histories from mid-2025. There is no official Java or C# SDK; C# exists only as community NuGet packages.

### Cited Findings
**github.com/ippanel** (type User, created 2020-02-18, blog http://ippanel.com) — [GitHub ippanel](https://github.com/ippanel)

| Repo | Stars | Forks | Last push | Registry | Downloads / release |
|---|---|---|---|---|---|
| php-rest-sdk | 28 | 13 | 2023-12-23 | Packagist `ippanel/php-rest-sdk` | 51,617 downloads, 28 favers ([Packagist](https://packagist.org/packages/ippanel/php-rest-sdk)) |
| python-rest-sdk | 11 | 6 | 2023-09-14 | PyPI `ippanel` 2.0.7 | Last release 2022-10-15; 805 downloads last month ([PyPI](https://pypi.org/project/ippanel/); [pypistats](https://pypistats.org/packages/ippanel)) |
| go-rest-sdk | 0 | 0 | 2022-10-15 | — | — ([pkg.go.dev](https://pkg.go.dev/github.com/ippanel/go-rest-sdk)) |

**github.com/ippanelcom** (created 2025-04-20; 6 public repos) — [GitHub ippanelcom](https://github.com/ippanelcom)

| Repo | Language | Stars | Forks | Created | Last push | License | Registry stats |
|---|---|---|---|---|---|---|---|
| Edge-Document | TypeScript (Docusaurus) | 14 | 3 | 2025-04-20 | 2026-07-11 | — | — |
| golang-sdk | Go | 3 | 0 | 2025-05-23 | 2025-05-23 | MIT | Supports SendWebservice, SendPattern, SendVOTP ([README](https://github.com/ippanelcom/golang-sdk)) |
| laravel-sdk | PHP | 9 | 1 | 2025-05-23 | 2026-05-01 | MIT | Packagist `ippanelcom/laravel-sdk`: 4,070 downloads ([Packagist](https://packagist.org/packages/ippanelcom/laravel-sdk)) |
| node-sdk | JavaScript | 2 | 0 | 2025-06-07 | 2025-06-08 | MIT | npm `ippanel-node-sdk` 1.0.1: 4,540 downloads in the year to 2026-11-29 ([npm](https://www.npmjs.com/package/ippanel-node-sdk)) |
| python-sdk | Python | 1 | 1 | 2025-06-09 | 2025-06-09 | MIT | — |
| n8n-node | TypeScript | 1 | 1 | 2025-06-12 | 2025-06-12 | MIT | npm `n8n-nodes-ippanel` 0.4.0: 744 downloads/yr ([npm](https://www.npmjs.com/package/n8n-nodes-ippanel)) |

- The Laravel SDK supports a `.env` `IPPANEL_API_KEY` and an overridable `IPPANEL_BASE_URL`. That allows pointing it at a reseller's own Edge host. — [laravel-sdk README](https://github.com/ippanelcom/laravel-sdk)
- The npm `ippanel-node-sdk` metadata points to `github.com/ippanel/node-sdk`, not to the actual ippanelcom repo. — [npm registry search](https://registry.npmjs.org/-/v1/search?text=ippanel)
- **Community PHP packages** (Packagist download counts):
  - pishran/ippanel-client 4,807
  - bita/message 4,670 (multi-provider)
  - mlk9/ippanel-laravel 1,163
  - smart-raya/ippanel-laravel 1,045
  - jalallinux/ippanel-php-rest-sdk 457
  - mahdigraph/laravel-sms 345
  - yiiman/mediana-sms 130
  - plus several multi-provider Laravel packages (shetabit/sms, alizeinodin/smsapi, …)
  
  — [Packagist search "ippanel"](https://packagist.org/search/?q=ippanel)
- **Community .NET:** RedmentCore.Communication.Sms.IpPanel 8.0.1 (1,973 downloads) and RedmentCore.Communication.Sms.IpPanelEdge 8.0.1 (503 downloads). — [NuGet search](https://www.nuget.org/packages?q=ippanel)
- **Community Rust:** crate `ippanel-sms` 0.1.0. — [docs.rs](https://docs.rs/crate/ippanel-sms/0.1.0)
- **Community npm multi-provider SDKs** that include Iranian providers: @mirad-work/sms-core, iran-sms, @alikhangholi/iran-sms. — [npm registry search](https://registry.npmjs.org/-/v1/search?text=ippanel)
- Mediana marketing claims "SDKs for all languages" and a "Playground". — [mediana.ir/modules/webservice](https://mediana.ir/modules/webservice/)

### Inferences
- The SDKs are thin wrappers, typically covering only webservice, pattern and VOTP. They were published in one burst when Edge launched and have barely been touched since; the Laravel SDK is the exception.
- No official SDK targets the Mediana API (api.mediana.ir), even though Mediana is the newer brand.
- Most real integrations probably go through the legacy PHP SDK, the plugins, and community packages. That creates a large legacy surface IPPanel must keep running.

### Gaps
- PyPI download counts for the new `ippanelcom/python-sdk` were not found, and its PyPI package name is not confirmed.
- No Java SDK, official or community, was found.
- GitHub commit and issue histories could not be fully retrieved because the GitHub API rate limit was hit.

---

## Q6. Plugins and integrations

### Takeaway
IPPanel distributes a large catalogue of free plugins off the WordPress.org directory. These cover WordPress, WooCommerce, Digits, Gravity Forms, OpenCart, PrestaShop, WHMCS, Joomla, Drupal, MihanPanel, and FREER. There is now one comprehensive "Mediana WordPress plugin", plus an n8n node and a CRM24 integration. Third-party plugins such as WP SMS (7,000+ installs) ship IPPanel and Mediana gateways.

### Cited Findings
- **Legacy plugin downloads on ippanel.co/lab** (all hosted at ippanel.com/files/plugin/…). — [ippanel.co/lab](https://ippanel.co/lab/)

  | Platform | Files |
  |---|---|
  | WordPress | wp-sms-ippanel-1.1, Ippanelsms-2.0.4, ippanel-sms-pro-gv-2.4 (Gravity-style) |
  | WooCommerce | persian-woocommerce-sms-ippanel-1.7, persian-woocommerce-sms |
  | Digits | digits-ippanel-7.9.3 |
  | OpenCart | smsippanel-2.1.ocmod, plus tutorial |
  | PrestaShop | tutorial |
  | WHMCS | whmcs-ippanelsms-2.5, plus PDF and video |
  | Joomla | com-ippanel, registration and newsletter |
  | Drupal | tutorial |
  | MihanPanel | mihanpanel-ippanel-1.3 |
  | FREER | FREER_SMS_ADDON_V2.0 |
  | Newsletter | smsnewsleter |

- **Mediana WordPress plugin** ("افزونه جامع وردپرس مدیانا"): "from login and registration of users to order notifications and SMS marketing, all in one free plugin… built on domestic infrastructure without dependency on foreign services". It is offered at panel route `/developers/plugins/mediana`. — [Panel bundle](https://ippanel.com/assets/index-DJB-_Bv4.js); [mediana.ir/modules/dedicated-plugin](https://mediana.ir/modules/dedicated-plugin/)
- Mediana's plugin library covers WordPress, WooCommerce, PrestaShop, OpenCart, Joomla and Drupal, with mobile login/registration, notifications and newsletters. — [mediana.ir/modules/plugins](https://mediana.ir/modules/plugins/)
- **WordPress.org:** no official IPPanel or Mediana plugin was found. Searches for "ippanel" and "mediana" return only third-party plugins. — [WordPress.org plugin API search](https://api.wordpress.org/plugins/info/1.2/?action=query_plugins&request[search]=ippanel)
  - WP SMS (WSMS): 7,000+ active installs, 4.1/5 (82%, 107 ratings), updated 2026-11-20. It has separate `ippanel` (Edge), `mediana` (api.mediana.ir) and `farazsms` (IranPayamak) gateways. — [wordpress.org/plugins/wp-sms](https://wordpress.org/plugins/wp-sms/); [gateway directory](https://plugins.svn.wordpress.org/wp-sms/trunk/includes/gateways/)
  - Other plugins with IPPanel support:
    - JAY Login & Register (100 installs)
    - Gravity Forms OTP Verification (100)
    - AryaByte OTP login (90)
    - Akay Digits Add-on (90)
    - PeproDev UPS (80)
    - Anar Toolkit (20)
    - Rahkar Toolkit (20)
    
    — [WordPress.org plugin API search](https://api.wordpress.org/plugins/info/1.2/?action=query_plugins&request[search]=ippanel)
- **n8n:** the official `n8n-nodes-ippanel` package (see Q5). — [GitHub ippanelcom/n8n-node](https://github.com/ippanelcom/n8n-node)
- **CRM24:** an integration guide dated 1402/08/18 (Nov 2023). — [ippanel.co/crm24-ippanel](https://ippanel.co/crm24-ippanel/)
- **WebEngage:** a Mediana API error code ("WebEngage is not enabled") implies a WebEngage connector. — [Mediana OpenAPI spec](https://developer.mediana.ir/spec/en)

### Inferences
- Hosting plugins off-directory avoids WordPress.org review delays, but it gives up discoverability and auto-updates. A newcomer with well-maintained, WordPress.org-listed WooCommerce/Digits plugins could win share among WordPress shops.

### Gaps
- No install counts are available for the off-directory IPPanel or Mediana plugins.
- Magento, Moodle and Zapier integrations: none found. Zapier is effectively unusable from Iran in any case.

---

## Q7. Pricing

### Takeaway
Two price books coexist.
- **Mediana** (current): subscription plans from free to 2.4M toman per year. Per-SMS "from" prices are 255 toman on Basic, 198 on Standard, 174 on Premium and 166 on Commercial.
- **ippanel.co** (legacy, Farzam Avazeh): lifetime "permanent" panels at 594k, 990k and 1.98M toman, with 169–219 toman per SMS.
- **Reseller packages** cost 1.98M to 4.95M toman, with buy prices of about 112–140 toman per SMS on standard lines.

Receiving is free, and blacklisted SMS costs are refunded.

### Cited Findings
**Mediana plans** (page retrieved 2026-12-01; prices in toman). — [mediana.ir bulk-SMS pricing](https://mediana.ir/services/social-networks/); [mediana.ir/sms](https://mediana.ir/sms/)

| Plan | Annual price | Per SMS "from" | Included |
|---|---|---|---|
| Basic (پایه) | Free | 255 | 2 free shared lines, 1 gift dedicated line |
| Standard | 720,000 | 198 | Email and messenger connection, link analysis, website analytics, AI assistant ×10, 1,000 free sends |
| Commercial (تجاری) | 2,400,000 | 166 | Unlimited AI assistant, 3,000 free sends |
| Premium (پریمیوم), "best-seller" | 998,400 (discounted from 1,248,000) | 174 | — |
| Professional | Negotiable | Negotiable | — |

- Monthly prices listed: 60,000, 200,000, and 130,000 → 83,200 (discounted). The mapping is presumably Standard, Commercial and Premium; this was inferred from order.

**ippanel.co user panels** (undated page, retrieved 2026-12-01; prices in toman). — [ippanel.co/price](https://ippanel.co/price/)

| Panel | One-time price (no annual renewal) | Per ad, service or blacklist SMS |
|---|---|---|
| Bronze | "توقف ارائه" (discontinued) | 219 |
| Silver | 594,000 | 206 |
| Gold | 990,000 | 187 |
| Diamond | 1,980,000 | 169 |

- Receiving is free.
- "4 toman approved by parliament is added to the SMS tariff".
- "In all operators blacklist costs are refunded".
- Lower panels can be upgraded by paying the difference.
- The panel activates instantly after online payment.
- The only document needed is a mobile number matching the national ID.

**ippanel.co reseller packages** (toman). — [ippanel.co/reseller](https://ippanel.co/reseller/)

| Package | Price | Per SMS |
|---|---|---|
| Level 1 | 1.98M (a second table says 1.99M) | 206 |
| Level 2 | 3.96M | 187 |
| Level 3 | 4.95M | 169 |

- Every package includes unlimited panel creation, own domain or subdomain, own or public payment gateway, no minimum charge, service line for users, web service and plugins.
- A further table gives reseller operator tariffs by level (L1 / L2 / L3):
  - Lines 50001, 50004, 50009, 1000, 2000, 3000, 9000, 021 and BTS: 140 / 126 / 112.
  - 50002 shared: 126 / 113 / 102.
  - "999 and EVENT": 277 / 252 / 224.
  - Voice, per 30 seconds: 140 / 126 / 112.
- The same table gives "panel price" 800k / 1.2M / 1.6M and free renewal. This is internally inconsistent with the first table.

**Edge doc samples** (2025; illustrative, unit unstated)
- `user/get_tariff` sample: `persian_mci 1330.0`, `english_mci 3325.0`, `persian_other 1463.0`, `english_other 3657.5`, for several line types including voice OTP. — [Edge docs: user-tariff.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/user/user-tariff.md)
- `calculate-price` sample: `mci_price 2370`, `other_price 2503`, `parts 1`. — [Edge docs: calculate-price.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/send/calculate-price.md)

**Surcharges**
- Behavioral smart sending costs 3× the base tariff (shown with 50% off). — [Panel bundle](https://ippanel.com/assets/index-DJB-_Bv4.js)
- Messenger sends are shown with 15% off. — [Panel bundle](https://ippanel.com/assets/index-DJB-_Bv4.js)

### Inferences
- The Edge samples are most likely in rials: 1330 rial ≈ 133 toman and 2370 rial ≈ 237 toman, which fits the 166–255 toman range above. Operator differentiation is MCI vs "other" (Irancell, Rightel), with "other" about 10% more expensive. English (Latin) messages are priced about 2.5× Persian per part in the sample.
- **Business-model shift:** from lifetime one-off panels (.co) to SaaS subscriptions plus usage, with feature gating such as UTM analytics, AI uses, API and pattern access by plan. Mediana API errors 1033 and 1034 make API and pattern access plan-gated.

### Gaps
- No dated, official per-operator (MCI / Irancell / Rightel) × (Persian / English) tariff table was found for Mediana. Only "from" prices are published.
- Dedicated-line purchase prices (e.g. 3000xxx, 50004xxx, 021 fixed-line numbers) are behind the panel's `/line/pricing` endpoint and were not retrieved.
- It is unclear whether the ".co" prices are current. The page is undated, and Bronze is marked discontinued.

---

## Q8. Technology stack evidence

### Takeaway
**Confirmed:**
- ArvanCloud CDN/WAF in front of all ippanel.com and mediana.ir hosts.
- A React + react-router SPA built with Vite, with Redux, moment.js, yup, zod and Google Tag Manager.
- Docusaurus 3.8.1 for the docs.
- WordPress 7.1.5 + Elementor for mediana.ir and ippanel.co.

**Strongly suggested by the evidence:**
- A Laravel (PHP) backend with Persian laravel-lang validation messages and the Laravel paginator.
- MongoDB for at least patterns.
- Go microservices (Go Fiber) behind or alongside it. Mediana is hiring for exactly "PHP, Laravel, Golang" and "Golang, Go Fiber, microservices".

### Cited Findings
**Hosting and CDN**
- `server: ArvanCloud` on ippanel.com, edge, api2, rest and docs.ippanel.com, mediana.ir, developer.mediana.ir and api.mediana.ir.
- All of these resolve to 185.143.233.64 and 185.143.234.64.
- `TS01…` cookies are set per subdomain.

— live `curl -I` of [ippanel.com](https://ippanel.com/), [edge.ippanel.com](https://edge.ippanel.com/v1); [DNS](https://cloudflare-dns.com/dns-query?name=edge.ippanel.com&type=A)

- apidoc.mediana.ir is served via Cloudflare. — [apidoc.mediana.ir](https://apidoc.mediana.ir/)
- ippanel.co, farazsms.com and iranpayamak.com are on ParsPack (`server: WCDN 3.9.65`, `x-turbo-charged-by: LiteSpeed`). — live `curl -I` of [ippanel.co](https://ippanel.co/)

**Panel front end**
- The HTML has a single `<div id="root">` plus portal, modal and drawer roots. It loads `/assets/index-DJB-_Bv4.js` as `type="module"` (Vite naming) and includes GTM `GTM-M48V4885`. — [ippanel.com](https://ippanel.com/)
- The roughly 2.3 MB bundle contains:
  - React (`useState` ×107; react-dom references), react-router, and redux / redux-toolkit error-URL references.
  - moment.js (×100), yup (×18), zod (×14), framer (×2), xlsx (×3).
  - Base URL `https://edge.ippanel.com`, plus references to `https://new.ippanel.com` and `https://reseller.ippanel.com`.
  - No Vue, Next.js or Nuxt markers.
  
  — [Panel bundle](https://ippanel.com/assets/index-DJB-_Bv4.js)
- The FarazSMS panel, for comparison, is also React (a 7.4 MB bundle) on api.iranpayamak.com, with arcaptcha. — [panel.farazsms.com](https://panel.farazsms.com/)

**Docs and marketing sites**
- docs.ippanel.com is Docusaurus v3.8.1 (`generator` meta), and the GitHub repo includes `docusaurus.config.ts`. — [docs.ippanel.com](https://docs.ippanel.com/); [Edge-Document](https://github.com/ippanelcom/Edge-Document)
- mediana.ir runs WordPress 7.1.5 with Elementor 3.31.5. — [mediana.ir](https://mediana.ir/)
- ippanel.co runs WordPress 7.1.5 with Elementor / Elementor Pro, PowerPack, AffiliateWP (affiliate program), Table Manager, and a custom "green" theme on Bootstrap and jQuery 3.6. — [ippanel.co](https://ippanel.co/)

**Backend clues**
- Edge validation messages such as "تکمیل گزینه پیام الزامی است" ("the message field is required") match the Persian Laravel validation translation pattern. — [Edge docs: webservice.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/send/webservice.md)
- The pagination meta (`current_page`, `from`, `last_page`, `path`, `per_page`, `to`, `total`) is the Laravel LengthAwarePaginator shape. — [Edge docs: bulk-recipient.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/report/bulk-recipient.md)
- `services.jspd` returns `cache-control: no-cache, private`, the Symfony/Laravel default. — live probe of [ippanel.com/services.jspd](https://ippanel.com/services.jspd)
- The pattern `id` "683c0ef4ad9979cd75066974" (a 24-hex ObjectId) with `updated_at` "2025-06-01T08:27:32.244000Z" points to MongoDB. — [Edge docs: create-pattern.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/pattern/create-pattern.md)
- The Edge gateway returns `content-type: text/plain; charset=utf-8` for JSON 401 bodies, and for a 404 at `/v1`. — live probe of [edge.ippanel.com](https://edge.ippanel.com/v1)

**Job postings (Jobinja)**
- Mediana "Senior Back-End Developer (PHP)": PHP, Laravel and Golang, 4+ years of PHP. Posted 1403/07/03 (≈ Sep/Oct 2024). — [Jobinja: Mediana Senior Back-End PHP](https://jobinja.ir/companies/mediana/jobs/Apyb/%D8%A7%D8%B3%D8%AA%D8%AE%D8%AF%D8%A7%D9%85-senior-back-end-developer-php-%D8%AF%D8%B1-%D9%85%D8%AF%DB%8C%D8%A7%D9%86%D8%A7)
- Mediana "Senior Golang Developer": scalable Go packages and microservices, Go web frameworks such as Go Fiber, Tehran, salary from 35M toman. — [Jobinja: Mediana Senior Golang](https://jobinja.ir/companies/mediana/jobs/CjvR/%D8%A7%D8%B3%D8%AA%D8%AE%D8%AF%D8%A7%D9%85-%D8%A8%D8%B1%D9%86%D8%A7%D9%85%D9%87-%D9%86%D9%88%DB%8C%D8%B3-%D8%A7%D8%B1%D8%B4%D8%AF-golang-%D8%AF%D8%B1-%D9%85%D8%AF%DB%8C%D8%A7%D9%86%D8%A7)

### Inferences
These are inferences, not confirmed facts.
- **Backend services:** Laravel monolith or services serve the legacy and Edge business logic: the validation strings, the paginator and the services.jspd route. Edge appears to sit behind a Go (likely Fiber) API gateway or edge layer, which would explain the "Edge" name, the text/plain error content type, and the `{"data":{"data":null}}` wrapper that differs from the Laravel responses. The Go SDK was the first new SDK released, which is consistent.
- **Data stores:** MongoDB is used for patterns, probably alongside MySQL or PostgreSQL. Not verified.
- **WAF:** `TS01xxxxxx` cookies are characteristic of an F5 BIG-IP ASM/Advanced WAF. Their presence behind ArvanCloud suggests an F5 appliance at origin, or ArvanCloud's WAF emulating it. Unverified.
- **Data centre:** everything runs from Iranian infrastructure (ArvanCloud), which matches the "domestic infrastructure" messaging. — [Panel bundle](https://ippanel.com/assets/index-DJB-_Bv4.js)

### Gaps
- No Server or X-Powered-By header from the origin was visible; ArvanCloud masks it.
- No LinkedIn or Quera postings were retrieved. The current openness of the Jobinja posts is unverified.
- The operator connectivity method (SMPP binds to MCI, Irancell and Rightel vs aggregator) is unknown.

---

## Q9. Strengths and weaknesses (evidence-based)

### Takeaway
IPPanel/Mediana's moat is distribution and data:
- Hundreds of thousands of claimed customers.
- A deep, self-serve, multi-level white-label reseller network.
- Proprietary targeting banks (postal code, city, BTS tower, jobs, demographics).
- A long tail of legacy plugins and SDK users.
- A fast push into AI campaigns, messengers, email and CDP.

Its weaknesses are developer experience and coherence:
- Five overlapping API generations and confusing brands (IPPanel vs Mediana vs ippanel.co).
- No webhooks for DLR or inbound.
- Inconsistent API typing, credentials accepted in URLs, and docs with Docusaurus template leftovers.
- Low SDK maintenance.

No independent user reviews or complaints could be found online.

### Cited Findings
**Strengths**
- **Scale claims:** 402k+ active customers, 2.5B+ messages in 1403, 2M+ SMS per day, 20k SMS per minute, 50k+ sender numbers. — [mediana.ir](https://mediana.ir/); [mediana.ir/sms](https://mediana.ir/sms/)
- **Reseller depth:** an API for KYC-validated user registration, ACL packages with price and discount, user tariffs, number assignment and parents tree; full rebranding with own domain and gateway. — [Edge docs: user/*](https://github.com/ippanelcom/Edge-Document/tree/HEAD/docs/user); [ippanel.co/reseller](https://ippanel.co/reseller/)
- **Targeting breadth:** postal code, province/county/city, map area, BTS towers (MCI and Irancell), job categories, gender and birth year, operator slicing. — [Edge docs: send/*](https://github.com/ippanelcom/Edge-Document/tree/HEAD/docs/send); [Panel bundle](https://ippanel.com/assets/index-DJB-_Bv4.js)
- **Multichannel and AI:** Bale/Rubika multimedia, email, VoIP OTP, omnichannel fallback API, AI copy and audience campaigns, journeys, CDP and web tracker. — [Mediana OpenAPI spec](https://developer.mediana.ir/spec/en); [Panel bundle](https://ippanel.com/assets/index-DJB-_Bv4.js)
- **Security features:** Google Authenticator or SMS 2FA, non-expiring API keys separate from 10-hour session tokens, an API call log, claimed IP whitelisting. — [Edge docs: login.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/auth/login.md); [mediana.ir/modules/webservice](https://mediana.ir/modules/webservice/)
- **OTP speed claim:** pattern sends bypass monitoring and arrive "in under three seconds". — [ippanel.co/lab](https://ippanel.co/lab/)
- **Developer reach:** the legacy PHP SDK has about 51.6k installs, there are many community Laravel, .NET and Rust wrappers, and gateways exist in WP SMS (7k installs). — [Packagist](https://packagist.org/packages/ippanel/php-rest-sdk); [wordpress.org/plugins/wp-sms](https://wordpress.org/plugins/wp-sms/)
- **Customer-friendly policies:** blacklisted-SMS refunds, refunds for undelivered SMS on delivery-based lines, free receiving, free shared lines and a gift dedicated line, a free tier and a 14-day trial. — [ippanel.co/price](https://ippanel.co/price/); [mediana.ir/sms](https://mediana.ir/sms/)
- **Credentials:** knowledge-based company status (1397), CRA badge, eNamad. — [mediana.ir/about-us](https://mediana.ir/about-us/); [ippanel.co/buy](https://ippanel.co/buy/)

**Weaknesses**
- **API fragmentation:** services.jspd, rest.ippanel.com, api2.ippanel.com, edge.ippanel.com and api.mediana.ir are all live, with different auth (`apikey`, `AccessKey`, raw `Authorization`, `X-API-KEY`) and different response envelopes. — live probes; [WP SMS gateways](https://plugins.svn.wordpress.org/wp-sms/trunk/includes/gateways/)
- **Docs quality:**
  - The Edge docs repo still contains Docusaurus tutorial pages, e.g. intro.md "Tutorial Intro… This is a test change for automatic deployment".
  - The docs homepage shows the template's default feature titles ("Easy to Use", "Focus on What Matters").
  - The docs say "bearer token" but no Bearer scheme is used.
  - The VOTP notes reference a nonexistent `from_number`.
  - The URL-send alias table has copy-paste errors.
  - The documented 401 example doesn't match the live response.
  
  — [Edge docs: intro.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/intro.md); [docs.ippanel.com](https://docs.ippanel.com/); [url.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/send/url.md); [votp.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/send/votp.md)
- **No push notifications:** no DLR or inbound webhooks in the Edge docs or the Mediana OpenAPI spec; polling only. — [Mediana OpenAPI spec](https://developer.mediana.ir/spec/en); [Edge docs: inbox-report.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/report/inbox-report.md)
- **Security smell:** API keys or passwords are accepted in GET query strings, and CORS allows `*` origins, methods and headers on Edge. — [Edge docs: url.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/send/url.md); live probe of [edge.ippanel.com](https://edge.ippanel.com/v1/api/send)
- **Persian-only error messages:** coarse codes (200-1, 400-1, 400-2), and an empty `message_code` on gateway errors. — [Edge docs: webservice.md](https://github.com/ippanelcom/Edge-Document/blob/HEAD/docs/send/webservice.md); live probe
- **Low SDK maintenance:** the new SDKs have 1–14 stars and most saw their last commits in May/June 2025. There is no official SDK for the Mediana API, and the npm package's repo link is wrong. — [GitHub ippanelcom](https://github.com/ippanelcom); [npm](https://www.npmjs.com/package/ippanel-node-sdk)
- **Brand confusion:**
  - IPPanel vs Mediana vs ippanel.co. The last is run by Farzam Avazeh, FarazSMS's company, which now uses its own IranPayamak platform.
  - ippanel.co itself publishes guidance on "identifying the original ippanel source".
  - Mediana's own figures conflict: 402k vs 380k customers, and 14+ vs 12+ years.
  
  — [ippanel.co/what-is-ippanel](https://ippanel.co/what-is-ippanel/); [mediana.ir](https://mediana.ir/); [mediana.ir/about-us](https://mediana.ir/about-us/)
- **Stale or inconsistent pricing content on ippanel.co:** a discontinued Bronze tier, and two reseller tables that contradict each other. — [ippanel.co/reseller](https://ippanel.co/reseller/); [ippanel.co/price](https://ippanel.co/price/)
- **Broken pages:** the Mediana voice-message service page returns 404, the services/marketing-automation and analytical-reports pages show copy-pasted email-service content, and legacy plugin links point to ippanel.com/files/…, which the SPA now serves. — [mediana.ir/services/voice-message](https://mediana.ir/services/voice-message/); [mediana.ir/services/marketing-automation](https://mediana.ir/services/marketing-automation/)
- **Plan gating:** API, pattern and dedicated-line access depend on the plan (errors 1032–1035). Sending windows are enforced by time of day (error 1062). — [Mediana OpenAPI spec](https://developer.mediana.ir/spec/en)

### Inferences
**Opportunities for a new Iranian SMS panel benchmarking against IPPanel**
1. Ship one clean, versioned REST API with an OpenAPI spec, Bearer auth, idempotency keys, numeric error codes in English and Persian, DLR and inbound webhooks with HMAC signatures, and documented rate limits. This is the clearest DX gap.
2. Offer official, maintained SDKs, at minimum PHP/Laravel, Node/TS, Python, Go and .NET, plus WordPress.org-listed WooCommerce/Digits plugins.
3. Match the reseller toolkit: rebranding, domain mapping, own gateway, per-user tariffs, sub-resellers, and KYC via Shahkar. This is table stakes for winning resellers from IPPanel.
4. Compete on targeting only if number-bank data rights can be obtained. This is IPPanel's hardest-to-replicate asset.
5. Exploit the brand confusion with a single clear brand and transparent per-operator pricing.

**Twilio benchmark** (general knowledge, not re-verified here): IPPanel falls short on status callbacks, consistent resource modelling, a published OpenAPI spec, and SDK maintenance. It exceeds Twilio on Iran-specific targeting and reseller white-labelling.

### Gaps
- No independent user reviews, complaints or forum threads about IPPanel or Mediana were found. Web searches in Persian returned only competitor marketing blogs such as melipayamak.com. The Telegram, Instagram, Divar and Iranmajazi forum content was not reachable through the search tool.
- No uptime or SLA data and no delivery-rate measurements were found.
- There is no evidence on support response quality beyond marketing claims: "lifetime phone, online and ticket support", and an AI ticket endpoint.
