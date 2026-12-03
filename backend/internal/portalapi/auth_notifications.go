package portalapi

// In-panel notifications and their preferences (notifications tag), and
// the dev outbox (dev/test only, outside the contract).

import (
	"context"
	"net/http"
	"strings"

	"tekmapayamak/internal/customers"
	"tekmapayamak/internal/notify"
	"tekmapayamak/internal/platform/httpx"
	"tekmapayamak/internal/platform/money"
	"tekmapayamak/internal/platform/msisdn"
	"tekmapayamak/internal/portalapi/portalgen"
)

// viewer is the notification reader of the request.
func viewer(ctx context.Context) notify.Viewer {
	p := principalFrom(ctx)
	v := notify.Viewer{UserID: p.UserID, TenantID: p.TenantID}
	for _, perm := range customers.RolePermissions[p.Role] {
		v.Permissions = append(v.Permissions, string(perm))
	}
	return v
}

// ListNotifications: GET /notifications — In-panel notifications of the user in the active account
func (s *Server) ListNotifications(ctx context.Context, req portalgen.ListNotificationsRequestObject) (portalgen.ListNotificationsResponseObject, error) {
	after, err := decodeIDCursor(req.Params.Cursor)
	if err != nil {
		return nil, err
	}
	items, next, unread, err := s.auth.notify.List(ctx, viewer(ctx), req.Params.Unread != nil && *req.Params.Unread,
		pageLimit(req.Params.Limit), after)
	if err != nil {
		return nil, authErr(ctx, err)
	}
	out := portalgen.ListNotifications200JSONResponse{Items: []portalgen.Notification{}, NextCursor: authCursor(next), Unread: unread}
	for _, n := range items {
		out.Items = append(out.Items, portalgen.Notification{Id: authUUID(n.ID), Kind: portalgen.NotificationKind(n.Kind),
			Title: n.Title, Body: authNullStr(n.Body), Link: authNullStr(n.Link), ReadAt: authNullTime(n.ReadAt), CreatedAt: n.CreatedAt})
	}
	return out, nil
}

// MarkNotificationsRead: POST /notifications/read — Mark notifications read (`ids`, or all when omitted)
func (s *Server) MarkNotificationsRead(ctx context.Context, req portalgen.MarkNotificationsReadRequestObject) (portalgen.MarkNotificationsReadResponseObject, error) {
	var ids []string
	if req.Body != nil && req.Body.Ids != nil {
		ids = make([]string, 0, len(*req.Body.Ids))
		for _, id := range *req.Body.Ids {
			ids = append(ids, id.String())
		}
		if len(ids) == 0 {
			return portalgen.MarkNotificationsRead204Response{}, nil
		}
	}
	if err := s.auth.notify.MarkRead(ctx, viewer(ctx), ids); err != nil {
		return nil, err
	}
	return portalgen.MarkNotificationsRead204Response{}, nil
}

func channelView(c notify.Channels) portalgen.ChannelPreference {
	return portalgen.ChannelPreference{Sms: c.SMS, Email: c.Email}
}

func preferencesView(p notify.Preferences) portalgen.NotificationPreferences {
	return portalgen.NotificationPreferences{
		LowBalance: channelView(p.For(notify.GroupLowBalance)), Kyc: channelView(p.For(notify.GroupKYC)),
		Templates: channelView(p.For(notify.GroupTemplates)), Webhooks: channelView(p.For(notify.GroupWebhooks)),
		Tickets: channelView(p.For(notify.GroupTickets)), LoginAlert: channelView(p.For(notify.GroupLoginAlert)),
		LowBalanceThreshold: int64(p.LowBalanceThreshold),
	}
}

// GetNotificationPreferences: GET /notification-preferences — Which events reach the user by SMS and email
func (s *Server) GetNotificationPreferences(ctx context.Context, _ portalgen.GetNotificationPreferencesRequestObject) (portalgen.GetNotificationPreferencesResponseObject, error) {
	p := principalFrom(ctx)
	prefs, err := s.auth.notify.Preferences(ctx, s.pool, p.UserID, p.TenantID)
	if err != nil {
		return nil, err
	}
	return portalgen.GetNotificationPreferences200JSONResponse(preferencesView(prefs)), nil
}

// UpdateNotificationPreferences: PUT /notification-preferences — Save the preferences
func (s *Server) UpdateNotificationPreferences(ctx context.Context, req portalgen.UpdateNotificationPreferencesRequestObject) (portalgen.UpdateNotificationPreferencesResponseObject, error) {
	p := principalFrom(ctx)
	b := req.Body
	ch := func(c portalgen.ChannelPreference) notify.Channels {
		return notify.Channels{SMS: c.Sms, Email: c.Email}
	}
	in := notify.Preferences{
		Channels: map[notify.Group]notify.Channels{
			notify.GroupLowBalance: ch(b.LowBalance), notify.GroupKYC: ch(b.Kyc), notify.GroupTemplates: ch(b.Templates),
			notify.GroupWebhooks: ch(b.Webhooks), notify.GroupTickets: ch(b.Tickets), notify.GroupLoginAlert: ch(b.LoginAlert),
		},
		LowBalanceThreshold: money.Rial(b.LowBalanceThreshold),
	}
	saved, err := s.auth.notify.SetPreferences(ctx, p.UserID, p.TenantID, in)
	if err != nil {
		return nil, err
	}
	return portalgen.UpdateNotificationPreferences200JSONResponse(preferencesView(saved)), nil
}

// authDevOutbox serves GET /portal/v1/_dev/outbox?mobile=…|email=… (dev
// and test only): the system SMS and emails a process would have sent,
// newest first, so one-time codes and links can be read without a phone.
func (s *Server) authDevOutbox(w http.ResponseWriter, r *http.Request) {
	to := ""
	if m := strings.TrimSpace(r.URL.Query().Get("mobile")); m != "" {
		c, err := msisdn.Normalize(m)
		if err != nil {
			httpx.WriteError(w, r, s.log, authProblem(http.StatusUnprocessableEntity, "invalid_mobile", "Not an Iranian mobile number"))
			return
		}
		to = c
	} else if e := strings.TrimSpace(r.URL.Query().Get("email")); e != "" {
		to = e
	}
	items, err := s.auth.notify.DevOutbox(r.Context(), to, 50)
	if err != nil {
		httpx.WriteError(w, r, s.log, httpx.Internal(err))
		return
	}
	type item struct {
		Channel   string `json:"channel"`
		To        string `json:"to"`
		Subject   string `json:"subject,omitempty"`
		Body      string `json:"body"`
		CreatedAt string `json:"createdAt"`
	}
	out := struct {
		Items []item `json:"items"`
	}{Items: []item{}}
	for _, it := range items {
		out.Items = append(out.Items, item{Channel: it.Channel, To: it.To, Subject: it.Subject, Body: it.Body,
			CreatedAt: it.CreatedAt.Format("2006-01-02T15:04:05.000000Z07:00")})
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}
