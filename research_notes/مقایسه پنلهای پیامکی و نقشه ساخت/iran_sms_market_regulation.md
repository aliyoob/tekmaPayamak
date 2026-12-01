# Iranian A2P / Bulk SMS Market: Regulation, Operator Access, Line Types, Competitors (excl. Kavenegar / MeliPayamak / IPPanel), Pricing, Pain Points, Emerging Channels

Research date: 1 Dec 2026 (10 Azar 1405). Persian dates are given as published, with approximate Gregorian dates where useful.

**Source caveat:** Persian web search results for this topic are dominated by MeliPayamak's blog (melipayamak.com). Its pages are used here only for facts about rules, line types and operator prices, and are flagged as vendor sources. MeliPayamak is not profiled; it is covered separately. Regulatory facts come from news outlets (Digiato, Zoomit, Tasnim, Hamshahri, Entekhab, Gadgetnews) and the published Supreme Council of Cyberspace resolution where possible. virgool.io could not be fetched (DNS failure), so Virgool comparison articles were not read.

---

## 1. Regulation & licensing: who licenses whom, what rules apply, and what changed in 2023–2026

### Takeaway
Bulk SMS in Iran has **two layers of regulators**:
- The **Ministry of Culture and Islamic Guidance (Ershad)** licenses SMS *content providers / service providers*. It does this through a bulk-SMS working group (کارگروه ساماندهی خدمات پیامکی ارزش افزوده و پیامک انبوه) set up by a 1393 Supreme Council of Cyberspace resolution. Only **9 providers** held this license as of Aban 1402.
- The **CRA (رگولاتوری)** regulates the mobile operators. It enforces consent (Resolution 270 / 3‑270), «لغو۱۱» and *800#.

SMS "panels" are mostly resellers on top of those licensed line owners. They enforce operator rules (identity documents, Shahkar matching, sending hours, content bans) through their own terms.

The biggest live change is a **Shahrivar 1405 (Sept 2026) National Cyberspace Center plan** with four parts:
- verify the identity of every sender number (سرشماره)
- fully separate advertising, service and transactional numbers
- build a central registration and monitoring system that all providers must log their operations into
- make it easier for users to block advertising SMS

The responsible bodies were given about 2 months to implement it.

### Cited Findings

**Legal foundation and licensing**
- The Supreme Council of Cyberspace approved «سیاست‌های ساماندهی خدمات پیامکی ارزش افزوده و پیامک انبوه در شبکه‌های ارتباطی» at session 21 on 1393/11/1 (21 Jan 2015). — [Ekhtebar (full text)](https://www.ekhtebar.ir/%d8%b3%db%8c%d8%a7%d8%b3%d8%aa%e2%80%8c%d9%87%d8%a7%db%8c-%d8%b3%d8%a7%d9%85%d8%a7%d9%86%d8%af%d9%87%db%8c-%d8%ae%d8%af%d9%85%d8%a7%d8%aa-%d9%be%db%8c%d8%a7%d9%85%da%a9%db%8c-%d8%a7%d8%b1%d8%b2%d8%b4/)
  - It defines "mass SMS" (پیامک انبوه) as messages from a specific sender, sent without the user's prior request or payment, for advertising or information.
  - It defines "communication service providers" as holders of Ministry of ICT network permits (the operators).
  - It defines "messaging content service providers" as entities licensed under Clause 3.
- **Clause 3:** content SMS services are possible only «با اخذ مجوز از وزارت فرهنگ و ارشاد اسلامی». The license holder bears responsibility for all activity. — [Ekhtebar](https://www.ekhtebar.ir/%d8%b3%db%8c%d8%a7%d8%b3%d8%aa%e2%80%8c%d9%87%d8%a7%db%8c-%d8%b3%d8%a7%d9%85%d8%a7%d9%86%d8%af%d9%87%db%8c-%d8%ae%d8%af%d9%85%d8%a7%d8%aa-%d9%be%db%8c%d8%a7%d9%85%da%a9%db%8c-%d8%a7%d8%b1%d8%b2%d8%b4/)
- Other clauses of the same resolution: — [Ekhtebar](https://www.ekhtebar.ir/%d8%b3%db%8c%d8%a7%d8%b3%d8%aa%e2%80%8c%d9%87%d8%a7%db%8c-%d8%b3%d8%a7%d9%85%d8%a7%d9%86%d8%af%d9%87%db%8c-%d8%ae%d8%af%d9%85%d8%a7%d8%aa-%d9%be%db%8c%d8%a7%d9%85%da%a9%db%8c-%d8%a7%d8%b1%d8%b2%d8%b4/)
  - **Clause 4:** providers may not transfer, sell or hand over subscriber data.
  - **Clause 5:** bulk SMS content is reviewed after publication; value-added SMS content is reviewed before it. Providers must give the working-group secretariat online oversight of content, message volume and audience groups.
  - **Clause 6:** operators must let users turn bulk-SMS reception on or off.
- **Status as of Aban 1402 (28 Oct 2023), at the working group's 39th meeting:** — [Tasnim, 6 Aban 1402](https://tasnimnews.ir/2979160)
  - Ershad chairs the working group. Its secretariat is the Center for Cultural and Art Development in Cyberspace.
  - Bulk-SMS service providers need an Ershad license to operate as "content operators", and **nine SMS service providers had been licensed**.
  - Licenses are **renewed annually**, conditional on a FATA Police security certificate. FATA also inspects providers every year.
  - Officials said some **MVNOs send content without the Ershad license**, which disrupts the market. They proposed bringing operators' SMS tariffs under working-group oversight with a revenue-sharing model.
  - About **5,000 bulk-SMS sender numbers** that drew public complaints had been deactivated.
  - Government bodies use a **"mask" service** (a name shown instead of a number) to prevent impersonation.
  - An online tool to check link-containing SMS for phishing was planned "by year's end".
  - More than **2,000 people** work directly for licensed providers.
- A May 2026 Zoomit article calls the **Ershad mass-SMS working group the official authority for bulk SMS**. It adds that the Supreme National Security Council and network-security bodies also made decisions on bulk SMS during the crisis. — [Zoomit, 27 Ordibehesht 1405](https://www.zoomit.ir/iran-news/459919-decrease-in-businesses-selling-by-internet-and-sms-shutdown/)
- **Historical note:** in Esfand 1393 (Feb 2015), Minister Vaezi said a 10-body committee chaired by Ershad was set up to monitor SMS content. The rules cover operators and their sub-entities, including content providers (فراهم‌کننده) and aggregators (تجمیع‌کننده). — [Fararu/ISNA, 1 Esfand 1393](https://fararu.com/fa/news/224300/)

**CRA (رگولاتوری) rules: consent, opt-out, blacklist, complaints**
- **Resolution 3‑270** of the Communications Regulatory Commission bans sending mass advertising, informational or value-added SMS without the subscriber's prior permission. — [Entekhab, 28 Ordibehesht 1404](https://www.entekhab.ir/fa/news/866838/)
  - Informational SMS from service numbers must end with «لغو ۱۱». Replying 11 unsubscribes; replying 12 re-subscribes.
  - *800# lets users enable or disable advertising SMS separately for each operator.
  - Complaints go to 195 (195.cra.ir).
  - Repeat violations are referred to the license holders' violations committee.
- An earlier CRA directive (Mehr 1402, about Oct 2023) set out operator duties: — [Digiato, 29 Mehr 1402](https://digiato.com/iran-technology-news/regulatory-operators-required-obtain-approval-subscribers-sending-bulk-sms)
  - Operators must obtain consent and request before sending bulk SMS.
  - They must act immediately against unsolicited senders and report the sender line (سرشماره) to the regulator so sending can be stopped.
  - The regulator promises complaint results within 24 hours.
- **History of the opt-out tools:** — [Digiato, 21 Azar 1402](https://digiato.com/iran-technology-news/advertising-sms-penalty-iran)
  - *800# launched in late 1396. In 2018 the CRA shared the opt-out list across operators, so opting out with one operator also blocks ads from the others.
  - About **30 million subscribers** had opted out by 2018.
  - «لغو۱۱» was added to ads from 1401.
  - CRA deputy Majid Haqi said violations committee cases are reviewed weekly. He described *800# as having "lost effectiveness". He said violations by Ershad-licensed content providers (CPs) are reported to Ershad.
- **Personal SIMs:** sending advertising SMS from a personal SIM is a violation, and the CRA has told operators to block bulk advertising from personal SIMs. — [Eghtesad Online](https://www.eghtesadonline.com/fa/news/151000/); [Taadol](https://www.taadolnewspaper.ir/fa/news/183216/)
- **Khordad 1405 (June 2026) enforcement:** — [Gadgetnews, 25 Khordad 1405](https://gadgetnews.net/1166238/anti-spam-sms-new-rules/)
  - The CRA announced "very heavy" fines for violating operators and service cutoffs for violating sender numbers.
  - It said it has activated IT-based monitoring, so violations are no longer found only through complaints.
  - If a business's advertising line is blocked for nuisance, **the owners' details are shared with other operators**, which may stop them activating new lines.
  - *800# is said not to affect banking SMS.

**New national plan (Shahrivar 1405 / Sept 2026)**
- A meeting chaired by Seyed Mohammad Amin Aghamiri (secretary of the Supreme Council of Cyberspace and head of the National Cyberspace Center) brought together the Ministry of ICT, Ershad and oversight bodies. It agreed on: — [Zoomit, 28 Shahrivar 1405](https://www.zoomit.ir/iran-news/467494-iran-bulk-sms-numbers-regulation/); [Hamshahri, 28 Shahrivar 1405](https://hamshahrionline.ir/news/1069990/); [Digiato, 28 Shahrivar 1405](https://digiato.com/iran-technology-news/will-finally-possible-get-rid-promotional-text-messages)
  - joint identity verification of bulk-SMS sender numbers
  - full separation of advertising, service and transactional sender numbers (to stop ads going out on service or transactional numbers)
  - a system to register and monitor advertising SMS, in which all providers must record their operations
  - more serious pursuit of user blocking of advertising SMS
- The bodies have **2 months** to implement. After that, gaps go to the Supreme Commission for Cyberspace Regulation (کمیسیون عالی تنظیم مقررات فضای مجازی). — same sources
- Problems the meeting named: — [Hamshahri](https://hamshahrionline.ir/news/1069990/)
  - access to and exchange of user data
  - **weak licensing and oversight of SMS companies**
  - ambiguity in the industry's technical and economic structure
  - unclear sender identities

**Operational rules as enforced by panels (vendor terms, reflecting operator requirements)**
- **Sending hours:** advertising lines may send only 8:00–22:00 on the same day. Sending from 22:00–08:00 needs a service line. — [MeliPayamak rules (vendor)](https://www.melipayamak.com/rules/)
- **Service-line conversion:** needs approval from the operator (it names Irancell's ارتباطات سیار) and a Shahkar check. No timeline is given. — [MeliPayamak rules (vendor)](https://www.melipayamak.com/rules/)
- **Service-line content:** service lines may only reach people who requested messages and only about the sender's own services. Sales, discount, congratulation and condolence messages are banned on them, even to existing customers. — [MeliPayamak rules (vendor)](https://www.melipayamak.com/rules/)
- **«لغو11» on all messages:** the same terms require «لغو11» on all advertising *and* service SMS, with the sender-number owner legally liable. — [MeliPayamak rules (vendor)](https://www.melipayamak.com/rules/)
- **Banned content:** gambling and betting, prize or winner announcements, unauthorized loans, Hajj permit trading, impersonating banks, operators or government, messages without an identifiable sender, and funeral or condolence messages (attributed to the regulator). — [MeliPayamak rules (vendor)](https://www.melipayamak.com/rules/)
  - Medical, drug and cosmetic ads need Ministry of Health and Medical Council (نظام پزشکی) permits.
  - Violations are reported to **پلیس فتا**.
- **Identity documents:**
  - Individuals: national ID and a selfie.
  - Legal entities: CEO ID, the official gazette (روزنامه رسمی), and a letter on letterhead.
  - Mobile number, national code and bank card must belong to the same person.
  - Resellers must verify sub-users and monitor their traffic. A violating sub-user's and reseller's documents go to FATA.
  - Reactivating a suspended panel needs a signed and fingerprinted commitment letter and takes about 7 working days.
  - — [MeliPayamak rules (vendor)](https://www.melipayamak.com/rules/)
- **3000 (Magfa) line changes:** the operator required end-user data on its lines to be updated in **Shahkar**, followed by OTP confirmation by the user. Link sending from **advertising 3000 numbers was restricted**. (Undated vendor update log, seen as a search snippet.) — [MeliPayamak updates (vendor)](https://www.melipayamak.com/updates/)
- **Panel-owner identity:** the operator verifies the panel owner's identity, then the owner's details are registered with the CRA. — [MeliPayamak blog (vendor), via search snippet](https://www.melipayamak.com/blog/posts/inquiry-of-sms-panel-owners/)
- **e-Namad:** e-Namad (اینماد) is a trust seal, not a business license. In 2021 more than 90% of the roughly 80,000 sites with e-Namad had no guild business license; the union had issued about 2,500 licenses. — [Zoomit (2021)](https://www.zoomit.ir/tech-iran/368051-most-businesses-enamad-do-not-have-license/)
  - Panels require e-Namad and an online business license from customers for some service lines (for example Shatel's 998). — [MeliPayamak operators article (vendor), 22 Aban 1404](https://www.melipayamak.com/blog/posts/operators-for-sms/)

### Inferences
- A new SMS-panel startup almost certainly does **not** need its own Ershad content-operator license if it resells capacity from one of the ~9 licensed line owners (Magfa, Asiatech, Armaghan Rah Talaei and others). It does inherit their KYC, monitoring and FATA-reporting obligations through contract. Getting its *own* license and direct operator SMPP links would be a much bigger, security-vetted process.
- The Shahrivar 1405 plan points to a coming **compliance moat**: identity-verified sender numbers, separated traffic classes and a central log. Panels that already have clean KYC, traffic classification (ad / service / transactional / OTP) and audit logs will be best placed. Panels that sell "send ads to the blacklist from a service line" are most exposed.
- Penalties are moving from operators toward **sender identities**: owner details are shared across operators once a line is blocked. Abuse by resold sub-accounts can therefore create real liability for a reseller.

### Gaps
- Full text of CRA Resolution 270 / 3‑270, and an official source for the 08:00–22:00 sending-hours rule. Only a vendor page states the hours.
- An official list of the 9 Ershad-licensed providers, and the license fee or process (application portal, required capital, FATA certificate steps).
- Whether the Shahrivar 1405 central registration/monitoring system (a «سامانه ساماندهی» equivalent) was launched by Azar 1405. No follow-up report was found.
- Data-retention periods for message logs: none found in any regulation reviewed.
- Whether an SMS-panel reseller needs a guild license from the نظام صنفی رایانه‌ای or the virtual businesses union. No definitive source found.
- An official rule on links in bulk SMS. Only vendor notes on 3000-line link limits, and the 1402 plan for a phishing link checker, were found.

---

## 2. Operator access, line types/prefixes, per-part rules and pricing benchmarks

### Takeaway
Panels do not usually connect to MCI, Irancell or Rightel directly. They buy capacity on **prefix-owning line operators / content providers**, each identified by a sender prefix:

| Prefix | Owner |
|---|---|
| 1000 | Rahyab Rayaneh Gostar |
| 2000 | Atiyeh Dadeh Pardaz |
| 3000 | Magfa |
| 50001 / 50009 | Rahyab Payam Gostaran |
| 50002 / 50004 | Armaghan Rah Talaei |
| 9000 | Asiatech |
| 998 | Shatel |
| 9999 | Samantel |
| 7007 | Jiring |
| 021 / 026 / 217000 | Asanak |

Pricing as of Azar 1405:
- Retail A2P prices are roughly **125–305 toman per Persian part** (70 characters). LBS (location-based) sends cost **~860–1,200 toman**.
- On top of that come a **40-rial government levy per part** and **10% VAT**.
- Operator retail P2P caps are only about 15–23 toman per part, so the A2P bulk price is a separate, much higher price layer.
- Operator tariffs rose several times between Ordibehesht 1404 and Aban 1405.

### Cited Findings

**Prefix and owner map (vendor article dated 22 Aban 1404 / 13 Nov 2025)** — [MeliPayamak "operators for SMS"](https://www.melipayamak.com/blog/posts/operators-for-sms/)

| Prefix | Owner | Notes |
|---|---|---|
| 1000 | Rahyab Rayaneh Gostar | Old operator, widely used by government; fast; good reports |
| 2000 | Atiyeh Dadeh Pardaz | Most complete refund (also refunds SMS to switched-off phones); high price; annual renewal |
| 3000 | Magfa | Widely used; fast; 8-digit numbers expensive; undelivered SMS refunded |
| 50001 / 50009 | Rahyab Payam Gostaran | Fast; custom digits |
| 50002 / 50004 | Armaghan Rah Talaei | 14-digit custom lines; no annual fee; can be converted to service lines |
| 9000 | Asiatech | Service-only from the start; lifetime 8-digit numbers; can send to blacklist |
| 998 | Shatel | Service lines for individuals; needs e-Namad and an online business license; 10-digit |
| 9999 | Samantel | Service lines for individuals and companies; 10-digit; "very low" tariff |
| 7007 | Jiring | Brand-name sending for large businesses; needs ticket approval before purchase |
| 021 / 026 / 041 / 051 / 071 | Asanak infrastructure | Landline-matched numbers |
| 217000 | Asanak infrastructure | Non-matching landline number |

- The same article says **no line can send to the blacklist unless it is converted to a service line**. — [MeliPayamak "operators for SMS"](https://www.melipayamak.com/blog/posts/operators-for-sms/)
- Magfa itself is a long-running IT company affiliated with the Iran Industrial Development and Renovation Organization (IDRO), registered in 1360 (1981). Its site lists the Central Bank and large state companies as clients, but makes no "3000" or licensing claims. — [magfa.com](https://magfa.com/)
- The prefixes 10004 and the "98…" range did not appear in any source found.

**How panels reach the networks (no direct SMPP documentation found)**
- Iran Ershad: licensed providers are "content operators" that deliver SMS for banks, agencies and government bodies. MVNOs that offer only basic SMS are criticized for competing with bulk-SMS firms. — [Tasnim, Aban 1402](https://tasnimnews.ir/2979160)
- Ghasedak's API takes a `LineNumber`. Leaving it empty turns on **line prioritization**, which falls back to another line if the chosen operator has a problem. — [ghasedak.me](https://ghasedak.me/)
- Carrier-side broadcast products: — [MeliPayamak rules (vendor)](https://www.melipayamak.com/rules/)
  - **Irancell BTS:** request 72 office hours in advance, minimum 50,000 SMS, no delivery reports.
  - **MCI LBS:** 72 office hours in advance, minimum 5,000 SMS, no delivery reports.

**Per-part rules**
- Pricing assumes 70 Persian or 160 Latin characters for a single SMS. Pages 2 and 3 of a multipart message hold slightly fewer characters. — [sms.ir pricing](https://sms.ir/pricing/)
- MeliPayamak's bulk page prices one Persian SMS as 70 characters and multiplies by the number of parts. — [MeliPayamak bulk cost (vendor)](https://www.melipayamak.com/blog/posts/cost-of-sending-bulk-sms/)
- The exact 67 / 153 multipart figures are the GSM concatenation standard; no Iranian source stated them.

**Operator tariff timeline (P2P / base tariffs and A2P)**

| Date | Change | Source |
|---|---|---|
| Ordibehesht 1404 (Apr 2025) | Promotional and service SMS tariffs **+25–30%**. Operators notified SMS providers directly, with no official announcement; providers and trade bodies said they were not consulted. Iran flat-prices promo, transactional and OTP SMS the same. | [Zoomit, 26 Farvardin 1404](https://www.zoomit.ir/tech-iran/438113-increased-cost-promotional-sms) |
| 23 Azar 1404 | CRA **+30%** on base call and SMS tariffs | [MeliPayamak (vendor), 1 Aban 1405](https://www.melipayamak.com/blog/posts/sms-cost-increased/) |
| Ordibehesht 1405 (May 2026) | Communications Regulatory Commission sets new caps (details below) | [Gadgetnews, 24 Ordibehesht 1405](https://gadgetnews.net/1153239/new-iran-sms-tariffs/) |
| Start of Tir 1405 | **≥20%** per part | [MeliPayamak (vendor), 1 Aban 1405](https://www.melipayamak.com/blog/posts/sms-cost-increased/) |
| 20 Shahrivar 1405 | **+45%** (attributed to a Mokhaberat Codal notice and a Ministry of Industry directive) | [MeliPayamak (vendor), 1 Aban 1405](https://www.melipayamak.com/blog/posts/sms-cost-increased/) |
| Start of Aban 1405 | **+40%** on SMS tariffs | [MeliPayamak (vendor), 1 Aban 1405](https://www.melipayamak.com/blog/posts/sms-cost-increased/) |

- The vendor's own linked news cites 45%, which conflicts with its 40% figure for Aban. No official notice was seen for the Tir, Shahrivar or Aban changes.
- Sms.ir CEO **Vahid Khosravi** (also deputy chair of the Iranian Internet Business Association) commented on the Ordibehesht 1404 rise. — [Zoomit, 26 Farvardin 1404](https://www.zoomit.ir/tech-iran/438113-increased-cost-promotional-sms)
  - He criticized the lack of transparency and cited a 45% minimum-wage rise and 32.5% inflation.
  - He predicted brands would cut reminder, discount and win-back campaigns.
- **Ordibehesht 1405 caps:** — [Gadgetnews, 24 Ordibehesht 1405](https://gadgetnews.net/1153239/new-iran-sms-tariffs/)
  - Persian SMS **116 rials**, English **289 rials**, on permanent SIMs.
  - Credit (prepaid) SIMs are capped 20% higher.
  - The caps are indexed annually from 1405 to the "small transactions threshold".
  - They replace the 1389 rules.
  - The article does not say whether the caps cover A2P.

**Operator retail P2P prices (MeliPayamak table, last reviewed 6 Aban 1405, toman per part)** — [MeliPayamak sms-pricing (vendor)](https://www.melipayamak.com/blog/posts/sms-pricing/)

| Operator | SIM type | Persian | English |
|---|---|---|---|
| MCI | Permanent | 16.2 | 40.4 |
| MCI | Credit | 19.4 | 48.4 |
| Irancell | Permanent | 20.2 | 44.4 |
| Irancell | Credit | 23.4 | 52.4 |
| Rightel | Permanent | 14.8 | 36.9 |
| Rightel | Credit | 17.6 | 43.9 |
| Samantel | – | 20.7 | 51.5 |
| Shatel Mobile | – | 23.4 | 52.4 |

- The Irancell–MCI gap of 4 toman is attributed to the **40-rial per-part budget-law charge**.
- The Tir 1405 version of the same page showed MCI permanent at 11.6 toman, which is consistent with the +40% Aban rise. — [search snippet of same page](https://www.melipayamak.com/blog/posts/sms-pricing/)

**Retail A2P / panel prices (toman per Persian part, late 1405)**

| Provider | Per-part price | Annual plan |
|---|---|---|
| sms.ir | Basic / Bronze 219 (range 135–260); Silver 199 (130–240); Gold 180 (125–215). Same price for all operators. | Basic free; Bronze 299K; Silver 999K; Gold 1.999M |
| Farazsms | Free 140–220; Silver 135–195; Gold 130–169; VIP 125–145. Headline "lowest in Iran: 125 toman". | Silver 289K (list 590K); Gold 890K; VIP 1.9M |
| Asanak | **610–650 rials (61–65 toman)** | — |
| MeliPayamak (benchmark only) | 1000/9000: 188–263; 2000/3000/5000x/021: 195–273; 998: 161–225; 9999: 218–305; BTS 169–236; **LBS 857–1,195**; **Bale messaging 348–486** | — |

- sms.ir adds the 40-rial levy on top, and offers bulk volume negotiation by phone. — [sms.ir pricing](https://sms.ir/pricing/)
- Asanak's page shows a 2021 copyright and 2024 image dates, so its price is probably outdated and conflicts with all other late-1405 figures. — [asanak.com](https://asanak.com/)
- MeliPayamak's large-volume rates: 160 toman per part at 100K–300K parts, down to 139 toman at 1.5M–2M parts (998 line). — [MeliPayamak bulk cost (vendor)](https://www.melipayamak.com/blog/posts/cost-of-sending-bulk-sms/)
- **Taxes on SMS tariffs:** 10% VAT plus the 40-rial levy, citing budget-law Note 6 clause (ی) and Article 72(ش) of the population law. — [MeliPayamak price page (vendor)](https://melipayamak.com/price); [rules](https://www.melipayamak.com/rules/)

**Dedicated-number prices (toman)**

| Prefix | sms.ir | MeliPayamak "from" price |
|---|---|---|
| 1000 | 100K–8.5M (8–14 digits) | 120K |
| 3000 | 30K–30M (7–14 digits) | 50K |
| 021 / 026 | 50K–7M | 100K |
| 998 | 600K–50M (10 digits) | 2.5M |
| 9000 | 2M–300M (8 digits) | 2.5M |
| 50002 / 50004 | – | 20K |
| 9999 | – | 600K |
| 217000 | – | 600K |

- sms.ir plans include a free gift line: 15-digit (Basic) down to 10-digit (Gold). — [sms.ir pricing](https://sms.ir/pricing/)
- Sources: [sms.ir pricing](https://sms.ir/pricing/); [MeliPayamak price (vendor)](https://melipayamak.com/price)

### Inferences
- **Implied market average:** 12 hemat (12,000 billion toman) of turnover across about 150 billion parts per year (Section 3) works out to about **80 toman per part**, well below SMB retail prices of 125–300 toman. That fits heavy bank and enterprise volume at low negotiated prices and SMB retail at high margins. This is an approximate figure from mixed-date numbers.
- Wholesale (line-owner to panel) prices are not public anywhere. Retail spreads between plans (for example 125 vs 219 toman at sms.ir) suggest the panel's per-part gross margin can be large for small customers.
- Operator tariffs have been rising in 20–45% steps several times a year with little notice. A newcomer needs **automatic price indexing**, and clear contract terms that allow price pass-through, from day one.
- **Multi-line failover** (as in Ghasedak's line prioritization) is a practical way to keep OTP running when a prefix operator has trouble.

### Gaps
- Actual wholesale A2P cost per part from line owners (Magfa, Armaghan, Asiatech and others) and their reseller onboarding terms (minimum commitment, deposit, SMPP or HTTP access).
- Whether panels can get **direct SMPP** to MCI, Irancell or Rightel, and on what terms. No primary source found; operator business pages were not reachable through search.
- Throughput limits (messages per second) per line or operator.
- Meaning of the 10004 and "98" prefixes: not found.
- Whether the Ordibehesht 1405 caps (116 / 289 rials) apply to A2P traffic.

---

## 3. Market structure: size, licensed layer, and notable players beyond the big three

### Takeaway
The national bulk-SMS market is about **150 billion parts per year** (≈410 million per day), worth **≈12 hemat** a year, with **~60% banking traffic** (National Cyberspace Center, Shahrivar 1405).

It has three tiers:
- **~9 Ershad-licensed line owners / content operators**
- many **panels and resellers** on top of them
- **mobile operators and MVNOs** at the bottom, some of which compete directly

Beyond the big three, the notable players are:
- **sms.ir:** ~400K customers, 16+ years, AI writing assistant, run by an influential CEO
- **Mediana:** 402K+ customers, 2.5B messages in 1403, omnichannel and AI
- **Ghasedak:** developer-first REST API, voice, international, line failover
- **Farazsms:** price-led, 125 toman headline
- **Sabanovin:** service lines, Zarinpal among displayed clients
- **Raygan SMS:** free sign-up and agency program
- **Asanak:** landline-matched numbers and webcall
- **Magfa:** the 3000 line owner and enterprise IT firm

### Cited Findings

**Market size**
- About **150 billion bulk SMS parts per year**, **60% banking**, turnover about **12 hemat** (12,000 billion toman). Source: National Cyberspace Center. — [Hamshahri, 28 Shahrivar 1405](https://hamshahrionline.ir/news/1069990/); [Zoomit](https://www.zoomit.ir/iran-news/467494-iran-bulk-sms-numbers-regulation/); [Digiato](https://digiato.com/iran-technology-news/will-finally-possible-get-rid-promotional-text-messages)
- Earlier figures (Aban 1402): ~**130 billion** commercial, banking and advertising SMS a year plus ~**90 billion "social responsibility"** SMS. — [Tasnim, 6 Aban 1402](https://tasnimnews.ir/2979160)
  - Officials claimed 90% of SMS are read within 3 minutes, against about 50% for messaging apps.
  - **Nine** licensed SMS service providers employ more than 2,000 people directly.

**Other players (beyond Kavenegar / MeliPayamak / IPPanel)**
- **sms.ir:** — [sms.ir](https://sms.ir/); [sms.ir pricing](https://sms.ir/pricing/)
  - 16+ years, ~**400K customers**, 99.99% uptime claim.
  - Brand-name sending (with regulator and carrier approval), service lines that reach the blacklist, Irancell BTS and LBS live sending, number-bank targeting by province, city, postal code or business category.
  - **XMA AI message assistant**, A/B testing, event-based campaigns, SMS auto-reply secretary.
  - REST API with GitHub SDKs; plugins for WordPress, WooCommerce, Digits, Gravity Forms and **n8n**.
  - Plan limits on team members, API keys and contacts; referral and reseller program.
  - CEO Vahid Khosravi is deputy chair of the Internet Business Association. — [Zoomit](https://www.zoomit.ir/tech-iran/438113-increased-cost-promotional-sms)
- **Mediana (مدیانا):** — [mediana.ir](https://mediana.ir/)
  - Claims 14+ years, **402K+ active customers**, **2.5B+ messages sent in 1403**.
  - Channels: SMS plus email marketing, **cloud telephony**, voice messages, Telegram/WhatsApp/"internal" messengers, and marketing automation (abandoned cart, usage alerts and budgets).
  - AI writing assistant; API with IP whitelisting, roles and rate limits; 14-day free trial.
  - CEO Sadegh Mohammadi spoke publicly during the 1404 war restrictions. — [Zoomit, 4 Tir 1404](https://www.zoomit.ir/tech-iran/442667-iran-sms-restrictions-hurt-digital-businesses)
- **Ghasedak (قاصدک):** — [ghasedak.me](https://ghasedak.me/); SDKs on [Packagist](https://packagist.org/packages/ghasedak/php) and [npm](https://npmjs.com/package/ghasedak)
  - REST/JSON API with an ApiKey header; SDKs for C#, PHP, Node.js, Python and Go.
  - Duplicate prevention with a check ID; inbound and delivery webhooks retried for one hour; **automatic line failover**.
  - **Voice messages (audio or TTS) to landline and mobile.**
  - A **verification/OTP service "without needing a dedicated service line"**.
  - International SMS to 200+ countries; email web service; 10,000-rial sign-up gift credit.
  - Its pricing page (ghasedak.io/sms-pricing) failed to load (certificate error).
- **Farazsms (فراز اس ام اس):** — [farazsms.com](https://farazsms.com/)
  - Price-led: "lowest rate in Iran, 125 toman".
  - All plans include blacklist sending, LBS, demographic targeting and a shared service line; international SMS to 148 countries.
  - Claims OTP delivery under 5 seconds; 30-day money-back guarantee; Android app with about 38K installs.
  - Docs at docs.farazsms.com; plugins for WordPress, WooCommerce, Gravity Forms and WHMCS; integrations with Holoo, Payam Gostar and Voiping.
- **Sabanovin (صبانوین):** — [sabanovin.com](https://www.sabanovin.com/)
  - Personal and business service lines, link sending, LBS, developer docs.
  - Displayed client logos include ZarinPal and Jojo.
  - No prices on the homepage.
- **Raygan SMS (رایگان اس ام اس):** — [raygansms.com](https://raygansms.com/)
  - Free registration and a free dedicated number; sending from a SIM card; claims it can reach numbers that blocked ads.
  - RESTful, XML and URL APIs; plugins for WordPress, WooCommerce and WHMCS; a "permanent income" agency (reseller) program.
  - Displayed client logos include Bank Melli and Bank Maskan.
- **Asanak (آسانک):** — [asanak.com](https://asanak.com/)
  - Owns landline-matched (021 and others) sender infrastructure; recipients can call the number back.
  - OTP sending, service lines, keyword auto-replies, and a new "Webcall cloud phone line".
  - Displayed clients include insurers, airlines, universities and carmakers.
- **Magfa (مگفا):** IDRO-affiliated IT company (owner of the 3000 prefix). It now markets messaging systems alongside data centers, cloud and smart-city work; clients include the Central Bank and Iran Khodro. — [magfa.com](https://magfa.com/); [MeliPayamak operators (vendor)](https://www.melipayamak.com/blog/posts/operators-for-sms/)
- Payam-resan, Amoot SMS, Farapayamak, Parsgreen and Novin Payamak: their sites were not fetched or failed (payamak-panel.com returned "socket closed"), so no verified data.

### Inferences
- The two largest "non-big-three" players (sms.ir and Mediana) each claim about 400K customers. Customer counts are clearly inflated by free-tier sign-ups, so **active-sender share is unknown**.
- Market feature parity is high: number-bank targeting, LBS/BTS, WordPress and WooCommerce plugins, service lines and reseller programs are table stakes. Differentiation is moving to **developer experience** (Ghasedak), **omnichannel and automation** (Mediana), **AI copy** (sms.ir, Mediana) and **price** (Farazsms).
- Because 60% of volume is banking, typically served by licensed line owners and enterprise contracts, the SMB and startup segment is where panel competition happens.

### Gaps
- Verified market share by provider; revenue of private players.
- Pricing and positioning for Payam-resan, Amoot, Farapayamak, Parsgreen, Novin Payamak and Ghasedak (pricing page unreachable).
- How the Ershad license count (9) has changed since 1402.

---

## 4. Customer pain points

### Takeaway
The recurring pains are:
- **OTP delays and failures**: codes stuck in bulk queues, unreachable blacklisted numbers, confusion over service lines vs pattern/template web service, and e-Namad gating for service-line access.
- **Opaque, frequent price increases** (40-rial levy plus VAT on top of advertised prices; annual plan fees with 80% renewal; non-refundable credit that expires).
- **Systemic outages caused by state SMS restrictions**: the 12-day war in Khordad 1404, the Dey 1404 communications cut, and a "recent war" that cut SMS traffic by over 80%.
- **Account suspensions and red tape**: KYC documents, about 7 working days to reactivate, and no delivery reports on BTS/LBS.

### Cited Findings
- **OTP failure mechanics:** OTPs (valid 60–120 seconds) sent alongside bulk traffic get stuck in operators' busy queues and expire. Regular promotional lines cannot reach blacklisted users. The vendor's fix is a service line plus a pattern (template) web service. — [MeliPayamak OTP guide (vendor)](https://www.melipayamak.com/blog/posts/sms-verification-code/?comments_page=2)
- **User comments on the same page** (about 5 years old) repeatedly ask about: — [same page](https://www.melipayamak.com/blog/posts/sms-verification-code/?comments_page=2)
  - codes not reaching blacklisted numbers
  - which plan or line to buy for OTP versus bulk
  - eligibility without e-Namad or a payment gateway (staff say e-Namad sites are "assessed")
  - plugin support beyond Digits (OpenCart, portal builders)
  - unclear per-message costs on shared service lines
  - voice OTP for blind users
  - verifying Instagram-only businesses (not supported)
- **Price shocks without notice:** — [Zoomit, 26 Farvardin 1404](https://www.zoomit.ir/tech-iran/438113-increased-cost-promotional-sms)
  - The Ordibehesht 1404 +25–30% increase was pushed to providers by direct operator notice; providers and the Internet Business Association were not consulted.
  - Small businesses are the most SMS-dependent and the most hurt.
- **Hidden or extra fees:** — [sms.ir pricing](https://sms.ir/pricing/); [MeliPayamak rules (vendor)](https://www.melipayamak.com/rules/)
  - The 40-rial per-part levy and 10% VAT are added to advertised rates.
  - Unused credit is deleted if a plan is not renewed within 6 months of expiry (sms.ir).
  - Panel renewals cost 80% of the original price; purchased credit cannot be refunded (MeliPayamak).
- **State-imposed outages:**
  - **12-day war (Khordad 1404 / June 2025):** "severe restriction" on service SMS. — [Zoomit, 4 Tir 1404](https://www.zoomit.ir/tech-iran/442667-iran-sms-restrictions-hurt-digital-businesses)
    - The head of the national union of virtual businesses (Reza Alfatnasab) said thousands of sites and stores were disrupted and asked for the restrictions to be lifted immediately.
    - Mediana's CEO said there was "a new restriction almost every day" and that his team worked 12 days around the clock to keep SMS running.
  - **18 Dey 1404 (Jan 2026):** complete cut of communications and internet from the night of 18 Dey; transactions fell 80%. — [Nabz-e-Bourse](https://nabzebourse.com/fa/news/122742/)
    - With SMS cut, many businesses could not send authentication codes, and Bale launched a free OTP service. — [Digiato, 21 Dey 1404](https://digiato.com/iran-technology-news/bale-messenger-otp-service-for-business)
    - Reader comments on that article reported Bale and Rubika login codes not arriving (anecdotal).
  - **"Recent war" (as reported 27 Ordibehesht 1405 / May 2026):** a Tehran E-commerce Association survey of about 1,000 businesses. — [Zoomit, 27 Ordibehesht 1405](https://www.zoomit.ir/iran-news/459919-decrease-in-businesses-selling-by-internet-and-sms-shutdown/); [Shargh](https://www.sharghdaily.com/بخش-%D9%81%D9%86%D8%A7%D9%88%D8%B1%DB%8C-298/1104232-%D9%82%D8%B7%D8%B9-%D9%BE%DB%8C%D8%A7%D9%85%DA%A9-%DA%A9%D8%A7%D9%87%D8%B4-%D8%AF%D8%B1%D8%B5%D8%AF%DB%8C-%D9%81%D8%B1%D9%88%D8%B4)
    - SMS traffic fell **more than 80%** while sending was limited to essentials such as OTP.
    - 78% of businesses said customer contact fell by more than 60%; 80% reported a sales drop of more than 50%.
    - About 33% named SMS their most important channel during the internet outage.
    - SMS had been restored weeks after the ceasefire, but the internet had not.
- **Spam fatigue and blacklist erosion:** — [Digiato, 21 Azar 1402](https://digiato.com/iran-technology-news/advertising-sms-penalty-iran)
  - The CRA itself said *800# had "lost effectiveness".
  - About 30M subscribers had opted out by 2018.
- **Suspension friction:** reactivation needs a signed and fingerprinted commitment and takes about 7 working days. BTS/LBS sends come with **no delivery reports** and no responsibility for delivery. — [MeliPayamak rules (vendor)](https://www.melipayamak.com/rules/)

### Inferences
- The highest-value gaps a newcomer can address:
  - **Guaranteed OTP SLAs**: a dedicated transactional route separate from bulk, multi-prefix failover, and automatic voice or Bale fallback.
  - **Transparent all-in pricing**: levy and VAT shown, published price-change notices, credit that never expires.
  - **Fast, digital KYC** (Shahkar-based) with clear eligibility for service lines.
  - **Honest real-time delivery reporting**, including per-operator latency.
- Outage resilience (status page, proactive notices during restrictions, automatic channel switching) is a credible trust differentiator, because every competitor is equally exposed to state shutdowns.

### Gaps
- Independent review data (Twitter/X, Virgool, Cafe Bazaar reviews) could not be collected: Virgool was unreachable and search returned mostly vendor pages. Competitor-specific complaint patterns (outage frequency, support response times, API doc quality) are therefore **not verified**.
- Exact dates and scope of the "recent war" SMS restriction referenced in Ordibehesht 1405. The article gives no dates.

---

## 5. Emerging channels and trends (2024–2026)

### Takeaway
1. **Domestic-messenger messaging is now a sellable channel:**
   - Bale launched a **free business OTP service** (safir.bale.ai) during the Dey 1404 SMS cut.
   - Panels already resell "Bale messaging" at about 350–490 toman per message.
2. **Voice OTP and voice messages** are offered by Ghasedak and Mediana (cloud telephony).
3. **AI copywriting assistants** (sms.ir XMA, Mediana) and automation and omnichannel (email plus SMS plus voice) are the new feature race.
4. **WhatsApp was unblocked** on 4 Dey 1403 (24 Dec 2024), but WhatsApp Business API access for Iranian businesses remains sanction-constrained and is unverified.
5. Nothing Iran-specific was found on RCS, flash call or SMS pumping, although international SMS routes (ghasedak, farazsms, MeliPayamak) create pumping exposure.

### Cited Findings
- **Bale OTP:** — [Digiato, 21 Dey 1404](https://digiato.com/iran-technology-news/bale-messenger-otp-service-for-business)
  - Bale announced an OTP service for businesses, **free of charge**, with registration through safir.bale.ai.
  - It launched while SMS was cut and the internet was down nationally.
  - Eitaa, Rubika and Soroush were not described as offering an equivalent.
- **Bale via SMS panels:** — [MeliPayamak price (vendor)](https://melipayamak.com/price); [MeliPayamak Bale rates (vendor)](https://www.melipayamak.com/blog/posts/bale-messenger-advertising-rates/)
  - Panel price for "Bale messaging" is 348–486 toman per message by plan.
  - Three routes to Bale users exist: official Bale ad placements, bulk messages through **Safir**, or sending through an SMS panel's Bale module, which sets up a business bot with brand name and logo.
- **Ghasedak voice:** voice messages to landline and mobile (audio or TTS), plus a verification service that does not need a dedicated service line. — [ghasedak.me](https://ghasedak.me/)
- **Mediana omnichannel:** — [mediana.ir](https://mediana.ir/)
  - SMS, email marketing, cloud telephony, voice messages, Telegram/WhatsApp and "internal messengers".
  - AI writing assistant; automation modules such as abandoned cart.
- **sms.ir:** XMA AI assistant, A/B testing, event-based campaigns, n8n integration, URL parameter tracking. — [sms.ir pricing](https://sms.ir/pricing/)
- **Voice OTP as a fallback** is promoted by vendors; a vendor blog presents it as a complement when SMS fails. — [MeliPayamak (vendor)](https://www.melipayamak.com/blog/posts/sms-verification-code/)
- **WhatsApp and Google Play unblocked:** the Supreme Council of Cyberspace session of 4 Dey 1403, chaired by President Pezeshkian, lifted the restrictions. Telegram, Instagram, YouTube and X stayed filtered. — [Mehr, 5 Dey 1403](https://www.mehrnews.com/news/6327094/); [Digiato](https://digiato.com/iran-technology-news/whatsapp-and-google-play-ban-is-lifted); [Iran International, 24 Dec 2024](https://www.iranintl.com/202412245843)
- **WhatsApp Business API for Iranian numbers:** an older vendor article (≈4 years old) said use with Iranian numbers is blocked, with workarounds offered by third parties. — [search result: Virgool/wamessenger (not fetched)](https://virgool.io/@wamessenger/)
- **Link-phishing checks:** in 1402 the Ershad working group planned an online tool to check link-containing SMS for phishing. — [Tasnim, Aban 1402](https://tasnimnews.ir/2979160)
  - A vendor guide advises against free link shorteners and recommends a branded SSL short link. — [MeliPayamak (vendor)](https://www.melipayamak.com/blog/posts/avoid-sms-blocking-guide/)
- **SMS pumping / OTP bombing (global background):** attackers repeatedly trigger OTP requests, often to premium or international numbers, and the victim pays the bill. Standard mitigations are CAPTCHA, a ~60-second resend interval, anomaly detection and blocking high-cost destinations. — [Okta](https://www.okta.com/blog/threat-intelligence/opportunistic-sms-pumping-attacks-target-customer-sign-up-pages/); [Alibaba Cloud](https://help.aliyun.com/en/sms/user-guide/verification-code-scams-and-message-flooding-1); [Group-IB](https://www.group-ib.com/blog/sms-pumping/)
- **International SMS from Iranian panels** is common: Ghasedak (200+ countries), Farazsms (148 countries), MeliPayamak (from $0.1 per message). — [ghasedak.me](https://ghasedak.me/); [farazsms.com](https://farazsms.com/); [MeliPayamak price](https://melipayamak.com/price)

### Inferences
- A newcomer can position as an **"OTP continuity" platform**: SMS on a service line, then Bale (Safir) or other domestic messengers, then voice call, behind one verify API with automatic failover. The Dey 1404 and war shutdowns show this is a live business need. Bale's free OTP undercuts SMS on price, but its reach depends on users having Bale installed.
- OTP-bombing tools that abuse public OTP endpoints probably target Iranian sites too, and international routes create IRSF exposure. No Iranian source confirmed either point; this is inference from the global pattern. **Built-in anti-pumping** (per-number and per-IP rate limits, geo-blocking of international destinations by default, spend caps, anomaly alerts) is a cheap differentiator. No competitor homepage mentioned fraud protection (sms.ir explicitly had none listed).
- The Shahrivar 1405 traffic-separation rule makes a **dedicated transactional/OTP product** both a compliance need and a marketing angle.

### Gaps
- Eitaa, Rubika and Soroush business APIs: no sources found on OTP or business-messaging APIs or pricing.
- Bale Safir API technical details and pricing beyond "free for OTP".
- Any Iranian RCS or flash-call deployments: none found.
- Current WhatsApp Business API eligibility for Iran-based businesses under Meta's terms: unverified.
- Iran-specific data on SMS-pumping losses.

---

## 6. Payment & business model

### Takeaway
The dominant model is an **annual panel plan** (free tier plus paid tiers from about 189K to 2.5M toman a year) combined with **prepaid SMS credit** priced per part by tier. Renewal discounts are around 80% of list. Credit is non-refundable and may expire. Gift credit is used for acquisition.

Most players run **reseller or agency programs**: resellers earn on panel sales plus a margin on their sub-users' traffic, sell under their own white-label branding, and are liable for their sub-users' KYC. Prices carry **10% VAT plus a 40-rial per-part levy**.

### Cited Findings
- **sms.ir:** Basic free; Bronze 299K, Silver 999K, Gold 1.999M toman a year. Credit is deleted 6 months after non-renewal. Referral and reseller earnings. — [sms.ir pricing](https://sms.ir/pricing/)
- **Farazsms:** tiered plans with gift credit (5K–80K toman) and a 30-day money-back guarantee. — [farazsms.com](https://farazsms.com/)
- **Raygan SMS:** an agency program marketed as "permanent income", with reseller plans and profit tables. — [raygansms.com](https://raygansms.com/)
- **Reseller economics example (vendor):** — [MeliPayamak reseller (vendor)](https://www.melipayamak.com/reseller/); [rules](https://www.melipayamak.com/rules/)
  - The reseller earns on system sales and on its clients' messages, and can brand the panel.
  - Renewal is 80% of the initial system cost.
  - The reseller is responsible for sub-user KYC and is reported to FATA with violating sub-users.
- **Taxes:** 10% VAT plus 40 rials per part on SMS tariffs; plan prices quoted VAT-inclusive. — [MeliPayamak price (vendor)](https://melipayamak.com/price)
- **e-Namad:** shown on competitor sites (Sabanovin, Raygan with Samandehi) and required by some panels from customers who want service lines or web service. — [sabanovin.com](https://www.sabanovin.com/); [raygansms.com](https://raygansms.com/); [MeliPayamak comments](https://www.melipayamak.com/blog/posts/sms-verification-code/?comments_page=2)
- **Zarinpal** appears as a displayed client of Sabanovin. This is evidence of the client relationship only, not of which payment gateway competitors use. — [sabanovin.com](https://www.sabanovin.com/)

### Inferences
- Annual "panel fees" act mainly as a lock-in and margin tool. A newcomer could differentiate with **no annual fee, pay-as-you-go, credit that never expires**, and transparent pass-through of levy and VAT. The risk is lower ARPU, which would need to be offset by API and OTP volume.
- With tariffs rising several times a year, **prepaid credit priced in fixed toman** exposes the panel to margin squeeze. Contracts should allow re-pricing of unused credit, or credit should be denominated in parts with a change-notice clause. This conflicts with the pain-point fix above, so it is a design trade-off.

### Gaps
- Which Shaparak IPGs (Zarinpal, IDPay, etc.) panels use, and the gateways' fees or restrictions for SMS-credit sales. Not found.
- How panels handle **سامانه مودیان** (Moadian e-invoicing) and official invoices (فاکتور رسمی). No panel-specific source found.
- White-label reseller margin percentages: not disclosed publicly.
