package pishgamrayan

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"tekmapayamak/internal/platform/msisdn"
	"tekmapayamak/internal/providers"
)

// Defaults for voice fields the provider requires but providers.TTSRequest
// / VoiceFileRequest / VoiceUpload may leave zero.
const (
	defaultVoiceTitle    = "tekma voice"
	defaultVoiceMaxTries = 1
)

// voiceNumber converts a canonical voice destination to the wire form:
// mobiles stay "989XXXXXXXXX" (as in the guide's samples), landlines are
// sent in the national "0…" form ("03131234567") until PishgamRayan
// confirms it accepts the "98…" form.
func voiceNumber(c string) (string, bool) {
	switch msisdn.KindOf(c) {
	case msisdn.DestMobile:
		return c, true
	case msisdn.DestLandline:
		return msisdn.National(c), true
	}
	return "", false
}

// voiceRecipients checks a voice batch like SubmitRequest.Validate does for
// SMS and returns the wire numbers.
func voiceRecipients(rs []providers.Recipient) ([]string, *providers.Error) {
	if len(rs) == 0 {
		return nil, badRequest(providers.ScopeRequest, "no recipients")
	}
	if len(rs) > MaxRecipients {
		return nil, badRequest(providers.ScopeRequest, fmt.Sprintf("%d recipients > limit %d", len(rs), MaxRecipients))
	}
	ids := make(map[string]bool, len(rs))
	numbers := make(map[string]bool, len(rs))
	out := make([]string, len(rs))
	for i, rc := range rs {
		if rc.MessageID == "" || ids[rc.MessageID] {
			return nil, badRequest(providers.ScopeRequest, fmt.Sprintf("recipient %d: empty or repeated message id", i))
		}
		ids[rc.MessageID] = true
		w, ok := voiceNumber(rc.MSISDN)
		if !ok {
			return nil, badRequest(providers.ScopeRequest, fmt.Sprintf("recipient %d: not a canonical mobile or landline", i))
		}
		if numbers[rc.MSISDN] {
			return nil, badRequest(providers.ScopeRequest, fmt.Sprintf("recipient %d: repeated number", i))
		}
		numbers[rc.MSISDN] = true
		out[i] = w
	}
	return out, nil
}

// acceptedAll is the result of a voice send the provider acknowledged with
// a batch id only.
func acceptedAll(rs []providers.Recipient, batch int64, code StatusCode) providers.SubmitResult {
	res := providers.SubmitResult{BatchRef: idString(batch), RawCode: code.String(), Results: make([]providers.RecipientResult, len(rs))}
	for i, rc := range rs {
		res.Results[i] = providers.RecipientResult{MessageID: rc.MessageID, Outcome: providers.OutcomeAccepted, Status: providers.StatusSubmitted}
	}
	return res
}

func parseRef(what, ref string) (int64, *providers.Error) {
	if strings.TrimSpace(ref) == "" {
		return 0, nil
	}
	id, err := strconv.ParseInt(strings.TrimSpace(ref), 10, 64)
	if err != nil || id <= 0 {
		return 0, badRequest(providers.ScopeRequest, what+" is not a PishgamRayan id (positive integer)")
	}
	return id, nil
}

func voiceTries(maxTries, minutes int) (int, int, *providers.Error) {
	if maxTries < 0 || minutes < 0 {
		return 0, 0, badRequest(providers.ScopeRequest, "max tries and minutes between tries must not be negative")
	}
	if maxTries == 0 {
		maxTries = defaultVoiceMaxTries
	}
	return maxTries, minutes, nil
}

// SendTTS implements providers.VoiceProvider with SendVoiceWithText
// (success 1). The provider needs sendDateTime at least 2 minutes ahead:
// a zero or earlier SendAt is moved to now + 2m30s. Zero Gender means male,
// zero MaxTries one attempt, an empty Title "tekma voice".
func (a *WSAdapter) SendTTS(ctx context.Context, r providers.TTSRequest) (providers.SubmitResult, error) {
	numbers, perr := voiceRecipients(r.Recipients)
	if perr != nil {
		return providers.SubmitResult{}, perr
	}
	if r.Sender == "" || strings.TrimSpace(r.Text) == "" {
		return providers.SubmitResult{}, badRequest(providers.ScopeRequest, "empty sender or text")
	}
	gender := TTSMale
	switch r.Gender {
	case 0, providers.VoiceMale:
	case providers.VoiceFemale:
		gender = TTSFemale
	default:
		return providers.SubmitResult{}, badRequest(providers.ScopeRequest, "unknown voice gender")
	}
	tries, minutes, perr := voiceTries(r.MaxTries, r.MinutesBetween)
	if perr != nil {
		return providers.SubmitResult{}, perr
	}
	group, perr := parseRef("voice group ref", r.ProviderGroupRef)
	if perr != nil {
		return providers.SubmitResult{}, perr
	}
	sendAt := r.SendAt
	if earliest := a.clock.Now().Add(TTSMinLead + ttsLeadMargin); sendAt.Before(earliest) {
		sendAt = earliest
	}
	title := strings.TrimSpace(r.Title)
	if title == "" {
		title = defaultVoiceTitle
	}
	resp, err := a.api.SendVoiceWithText(ctx, SendVoiceWithTextRequest{
		Title: title, SenderNumber: r.Sender, RecipientNumbers: numbers, VoiceText: r.Text, Gender: gender,
		MaxTryCount: tries, MinuteBetweenTries: minutes, SendDateTime: At(sendAt), VoiceMessageGroupID: group,
	})
	if err != nil {
		return providers.SubmitResult{}, providers.AsError(err)
	}
	return acceptedAll(r.Recipients, resp.MessageID, resp.StatusCode), nil
}

// SendVoiceFile implements providers.VoiceProvider with SendVoice (success
// 1). FileRef is the voiceId from UploadVoice; it must be approved.
func (a *WSAdapter) SendVoiceFile(ctx context.Context, r providers.VoiceFileRequest) (providers.SubmitResult, error) {
	numbers, perr := voiceRecipients(r.Recipients)
	if perr != nil {
		return providers.SubmitResult{}, perr
	}
	if r.Sender == "" {
		return providers.SubmitResult{}, badRequest(providers.ScopeRequest, "empty sender")
	}
	voiceID, perr := parseRef("voice file ref", r.FileRef)
	if perr != nil {
		return providers.SubmitResult{}, perr
	}
	if voiceID == 0 {
		return providers.SubmitResult{}, badRequest(providers.ScopeRequest, "empty voice file ref")
	}
	tries, minutes, perr := voiceTries(r.MaxTries, r.MinutesBetween)
	if perr != nil {
		return providers.SubmitResult{}, perr
	}
	resp, err := a.api.SendVoice(ctx, SendVoiceRequest{
		SenderNumber: r.Sender, RecipientNumbers: numbers, VoiceID: voiceID,
		MaxTryCount: tries, MinuteBetweenTries: minutes, SendDateTime: At(r.SendAt),
	})
	if err != nil {
		return providers.SubmitResult{}, providers.AsError(err)
	}
	return acceptedAll(r.Recipients, resp.MessageID, resp.StatusCode), nil
}

// SendVoiceOTP implements providers.VoiceProvider with SendVoiceOtp:
// success needs statusCode 41 and both nested error fields 0 (see
// voiceOTPNestedError for their classification). Code must be 4–8 digits
// without a leading zero (the wire field is an integer); empty lets the
// provider generate a 5-digit code, returned in VoiceOTPResult.Code.
func (a *WSAdapter) SendVoiceOTP(ctx context.Context, r providers.VoiceOTPRequest) (providers.VoiceOTPResult, error) {
	number, ok := voiceNumber(r.MSISDN)
	if !ok {
		return providers.VoiceOTPResult{}, badRequest(providers.ScopeRequest, "voice OTP destination is not a canonical mobile or landline")
	}
	if r.Sender == "" {
		return providers.VoiceOTPResult{}, badRequest(providers.ScopeRequest, "empty sender")
	}
	var code int64
	if r.Code != "" {
		if !validOTPCode(r.Code) {
			return providers.VoiceOTPResult{}, &providers.Error{
				Class: providers.ClassPermanent, Scope: providers.ScopeRequest, Code: CodeInvalidOTPCode.ErrorCode(),
				Message: CodeInvalidOTPCode.Description() + " (and must not start with 0)",
			}
		}
		code, _ = strconv.ParseInt(r.Code, 10, 64)
	}
	resp, err := a.api.SendVoiceOtp(ctx, SendVoiceOtpRequest{SenderNumber: r.Sender, Number: number, OptionalCode: code})
	if err != nil {
		pe := providers.AsError(err)
		a.log.WarnContext(ctx, "pishgamrayan voice OTP failed", slog.String("code", pe.Code), slog.String("class", string(pe.Class)))
		return providers.VoiceOTPResult{}, pe
	}
	read := string(resp.GeneratedCode)
	if read == "" {
		read = r.Code
	}
	return providers.VoiceOTPResult{
		BatchRef: idString(resp.MessageID), QuickSendRef: idString(resp.QuickSendID), Code: read, RawCode: resp.StatusCode.String(),
	}, nil
}

// validOTPCode: 4–8 ASCII digits, first digit not 0.
func validOTPCode(s string) bool {
	if len(s) < 4 || len(s) > 8 || s[0] == '0' {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// UploadVoice implements providers.VoiceProvider with UploadVoiceMessage
// (success 50 and uploadVoiceErrors 0) and returns the voiceId. The file
// must then be approved (VoiceFileStatus) before SendVoiceFile.
func (a *WSAdapter) UploadVoice(ctx context.Context, u providers.VoiceUpload) (string, error) {
	if u.Sender == "" || len(u.Audio) == 0 {
		return "", badRequest(providers.ScopeRequest, "empty sender or audio")
	}
	group, perr := parseRef("voice group ref", u.ProviderGroupRef)
	if perr != nil {
		return "", perr
	}
	title := strings.TrimSpace(u.Title)
	if title == "" {
		title = defaultVoiceTitle
	}
	resp, err := a.api.UploadVoiceMessage(ctx, UploadVoiceRequest{
		SenderNumber: u.Sender, Title: title, File: u.Audio, IsPersist: u.Persist, VoiceMessageGroupID: group,
	})
	if err != nil {
		return "", providers.AsError(err)
	}
	if resp.VoiceID == 0 {
		return "", badResponse(epUploadVoice, 200, fmt.Errorf("success without voiceId"))
	}
	return idString(resp.VoiceID), nil
}

// VoiceFileStatus implements providers.VoiceProvider with GetVoiceStatus.
func (a *WSAdapter) VoiceFileStatus(ctx context.Context, sender, fileRef string) (providers.VoiceApproval, error) {
	voiceID, perr := parseRef("voice file ref", fileRef)
	if perr != nil {
		return 0, perr
	}
	if voiceID == 0 {
		return 0, badRequest(providers.ScopeRequest, "empty voice file ref")
	}
	resp, err := a.api.GetVoiceStatus(ctx, VoiceStatusRequest{SenderNumber: sender, VoiceID: voiceID})
	if err != nil {
		return 0, providers.AsError(err)
	}
	switch resp.VoiceStatus {
	case VoiceStatusPending:
		return providers.VoicePending, nil
	case VoiceStatusApproved:
		return providers.VoiceApproved, nil
	case VoiceStatusRejected:
		return providers.VoiceRejected, nil
	case VoiceStatusPendingPhone:
		return providers.VoicePendingPhone, nil
	}
	return 0, badResponse(epGetVoiceStatus, 200, fmt.Errorf("undocumented voiceStatus %d", resp.VoiceStatus))
}

// CreateVoiceGroup implements providers.VoiceGroupManager: it creates a
// voice group (CreateVoiceMessageGroup) and returns its id in decimal.
func (a *WSAdapter) CreateVoiceGroup(ctx context.Context, title string) (string, error) {
	if strings.TrimSpace(title) == "" {
		return "", badRequest(providers.ScopeRequest, "empty voice group title")
	}
	resp, err := a.api.CreateVoiceMessageGroup(ctx, CreateVoiceGroupRequest{Title: title})
	if err != nil {
		return "", providers.AsError(err)
	}
	return idString(resp.VoiceMessageGroupID), nil
}

// VoiceGroups implements providers.VoiceGroupManager: the organization's
// voice groups (GetVoiceMessageGroups), Ref = the group id in decimal.
func (a *WSAdapter) VoiceGroups(ctx context.Context) ([]providers.VoiceGroup, error) {
	gs, err := a.api.GetVoiceMessageGroups(ctx)
	if err != nil {
		return nil, providers.AsError(err)
	}
	out := make([]providers.VoiceGroup, 0, len(gs))
	for _, g := range gs {
		out = append(out, providers.VoiceGroup{Ref: idString(g.ID), Title: g.Title})
	}
	return out, nil
}
